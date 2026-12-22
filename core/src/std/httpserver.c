// httpserver.c: platform/http's server, HTTP/1.1 (RFC 9110, 9112) over
// TCP, the same C on every system that can listen (macOS, iOS, Linux,
// Android, Windows); the web can't, and says so.
//
// Each server has a thread of its own, which listens, accepts, reads
// and parses requests and writes replies, all its sockets non-blocking
// in one poll() loop (WSAPoll on Windows). The main thread never touches
// a socket: the requests read whole in a turn (each its head, then its
// body, to the limits) are posted to it together, where each runs the
// server's dispatch closure (platform/http's, which calls the app's
// handler) as a task of its own, owned by the server; the reply goes
// back as bytes the thread writes, the replies made before it next
// looks taken at once. One request is answered at a time on a
// connection: the next one (pipelined, or after a keep-alive) is read
// once the last reply is written. A client that goes away while its
// reply streams cancels the handler's task.
//
// With workers (rfcs/0020), a server has that many loops, each a thread
// that does the same I/O and runs the handlers itself: its own
// scheduler (an ak_loop), signal graph and owner, the requests it reads
// made ready on it, its replies written by it, with no other thread in
// between. Each loop has its own listening socket where the system
// spreads connections between them (SO_REUSEPORT on Linux), else they
// share one; a connection is its loop's from accept to close. The
// dispatch closure, checked and frozen (ak_share) as serve starts, is
// every loop's. The main thread holds the group: it starts the loops,
// tells them to close, and answers close and wait once all have ended.
//
//	http.srvOpen(dispatch, host, port, limits, tls, workers) -> int    a server's handle; 0 where none can listen; throws when the dispatch can't be shared by workers
//	http.srvListen(h) -> Task<string>        "" once it listens, else why it can't
//	http.srvPort(h) -> int                   the port it listens at
//	http.srvClose(h, graceMs) -> Task<void>  it stops: once everything has
//	http.srvWait(h) -> Task<void>            once it has stopped
//	http.srvRequest(id) -> [string]          method, path, query, remote, then names and values
//	http.srvBody(id) -> bytes
//	http.srvReply(id, status, headers, body) throws
//	http.srvStart(id, status, headers) throws -> bool   a streamed reply's head; false: no body goes
//	http.srvWrite(id, data) -> Task<bool>    a piece of it; false once the client's gone
//	http.srvEnd(id)
//
// limits: header bytes, body bytes, connections, and the header, read
// and idle timeouts in milliseconds. tls: a TLS configuration (platform/net's
// net.serverTLS, tls.c's), 0 for none.
//
// TLS (HTTPS) is a layer between the socket and the buffers (conn's in
// and out), on the server's thread, the parser and the protocol above it
// the same: tls.h's, reached through ak_tls_layer, so a server without
// TLS doesn't link it. A connection's handshake goes as it's accepted,
// within the header timeout; one that fails closes it.
#if defined(__APPLE__)
#define _DARWIN_C_SOURCE
#elif !defined(_WIN32)
#define _POSIX_C_SOURCE 200809L
#define _DEFAULT_SOURCE
#endif
#if !defined(__wasm__)
#include "std/sock.h"  // before windows.h (base/thread.h's)
#include "std/tls.h"
#endif
#include "std/std.h"
#include "std/httpserver.h"
#include "rt/sched.h"
#include "rt/cycle.h"
#include "base/thread.h"
#include "signal/signal.h"
#include "vm/vm.h"

#include <errno.h>
#include <stdatomic.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

// ---- The parser ----

static bool tchar(uint8_t c) {
	if ((c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) return true;
	switch (c) {
	case '!': case '#': case '$': case '%': case '&': case '\'': case '*': case '+':
	case '-': case '.': case '^': case '_': case '`': case '|': case '~':
		return true;
	}
	return false;
}

static uint8_t lower(uint8_t c) { return c >= 'A' && c <= 'Z' ? (uint8_t)(c + 32) : c; }

static bool ieq(const char *a, size_t n, const char *b) {
	size_t m = strlen(b);
	if (n != m) return false;
	for (size_t i = 0; i < n; i++)
		if (lower((uint8_t)a[i]) != (uint8_t)b[i]) return false;
	return true;
}

size_t ak_http_head_end(const char *b, size_t n, size_t *from) {
	size_t i = *from;
	for (; i < n; i++) {
		if (b[i] != '\n') continue;
		if (i + 1 >= n) break;
		if (b[i + 1] == '\n') return i + 2;
		if (b[i + 1] == '\r') {
			if (i + 2 >= n) break;
			if (b[i + 2] == '\n') return i + 3;
		}
	}
	*from = i;
	return 0;
}

// line finds the line at b[*p:n]: its end without CR LF; *p moves past
// it. false when no LF ends it, or a CR is inside it.
static bool line(const char *b, size_t n, size_t *p, size_t *end) {
	const char *lf = memchr(b + *p, '\n', n - *p);
	if (!lf) return false;
	size_t e = (size_t)(lf - b);
	size_t next = e + 1;
	if (e > *p && b[e - 1] == '\r') e--;
	if (memchr(b + *p, '\r', e - *p)) return false;
	*end = e;
	*p = next;
	return true;
}

int ak_http_parse_head(const char *b, size_t n, ak_http_head *h) {
	h->nfields = 0;
	size_t p = 0, e;
	if (!line(b, n, &p, &e)) return 400;
	// method SP request-target SP HTTP-version
	size_t i = 0;
	while (i < e && tchar((uint8_t)b[i])) i++;
	if (i == 0 || i >= e || b[i] != ' ') return 400;
	h->method = b;
	h->method_len = i;
	size_t t = ++i;
	while (i < e && b[i] != ' ') {
		uint8_t c = (uint8_t)b[i];
		if (c < 0x21 || c == 0x7f) return 400;
		i++;
	}
	if (i == t || i >= e) return 400;
	h->target = b + t;
	h->target_len = i - t;
	i++;
	if (e - i != 8 || memcmp(b + i, "HTTP/", 5) != 0) return 400;
	char major = b[i + 5], minor = b[i + 7];
	if (major < '0' || major > '9' || b[i + 6] != '.' || minor < '0' || minor > '9') return 400;
	if (major != '1') return 505;
	h->minor = minor - '0';
	for (;;) {
		size_t s = p;
		if (!line(b, n, &p, &e)) return 400;
		if (e == s) return 0;  // the empty line: the head's end
		if (b[s] == ' ' || b[s] == '\t') return 400;  // obs-fold
		size_t k = s;
		while (k < e && tchar((uint8_t)b[k])) k++;
		if (k == s || k >= e || b[k] != ':') return 400;  // no space before the colon
		size_t v = k + 1;
		while (v < e && (b[v] == ' ' || b[v] == '\t')) v++;
		size_t ve = e;
		while (ve > v && (b[ve - 1] == ' ' || b[ve - 1] == '\t')) ve--;
		for (size_t j = v; j < ve; j++) {
			uint8_t c = (uint8_t)b[j];
			if ((c < 0x20 && c != '\t') || c == 0x7f) return 400;
		}
		if (h->nfields == h->cap) return 431;
		h->fields[h->nfields++] = (ak_http_field){b + s, k - s, b + v, ve - v};
	}
}

// each calls fn with each comma-separated element of v (without the
// whitespace around it, empty ones too); stops at fn's false.
typedef bool (*elem_fn)(const char *s, size_t n, void *ctx);

static bool each(const char *v, size_t n, elem_fn fn, void *ctx) {
	size_t i = 0;
	for (;;) {
		size_t j = i;
		while (j < n && v[j] != ',') j++;
		size_t a = i, z = j;
		while (a < z && (v[a] == ' ' || v[a] == '\t')) a++;
		while (z > a && (v[z - 1] == ' ' || v[z - 1] == '\t')) z--;
		if (!fn(v + a, z - a, ctx)) return false;
		if (j >= n) return true;
		i = j + 1;
	}
}

typedef struct {
	int64_t len;  // -1: none yet
	bool bad;
} cl_ctx;

static bool cl_elem(const char *s, size_t n, void *p) {
	cl_ctx *c = p;
	if (n == 0 || n > 15) {
		c->bad = true;
		return false;
	}
	int64_t v = 0;
	for (size_t i = 0; i < n; i++) {
		if (s[i] < '0' || s[i] > '9') {
			c->bad = true;
			return false;
		}
		v = v * 10 + (s[i] - '0');
	}
	if (c->len >= 0 && c->len != v) {
		c->bad = true;
		return false;
	}
	c->len = v;
	return true;
}

typedef struct {
	int n, chunked_at;  // codings seen; the last "chunked"'s index (-1)
	bool empty;
} te_ctx;

static bool te_elem(const char *s, size_t n, void *p) {
	te_ctx *c = p;
	if (n == 0) {
		c->empty = true;
		return true;
	}
	if (ieq(s, n, "chunked")) c->chunked_at = c->n;
	c->n++;
	return true;
}

typedef struct {
	bool close, keep_alive;
} conn_ctx;

static bool conn_elem(const char *s, size_t n, void *p) {
	conn_ctx *c = p;
	if (ieq(s, n, "close")) c->close = true;
	else if (ieq(s, n, "keep-alive")) c->keep_alive = true;
	return true;
}

void ak_http_interpret(const ak_http_head *h, ak_http_info *in) {
	*in = (ak_http_info){.length = -1};
	in->head = h->method_len == 4 && memcmp(h->method, "HEAD", 4) == 0;
	cl_ctx cl = {.len = -1};
	te_ctx te = {.chunked_at = -1};
	conn_ctx cn = {0};
	int hosts = 0;
	bool has_cl = false, has_te = false, expect = false, expect_bad = false;
	for (uint32_t i = 0; i < h->nfields; i++) {
		const ak_http_field *f = &h->fields[i];
		if (ieq(f->name, f->name_len, "content-length")) {
			has_cl = true;
			each(f->value, f->value_len, cl_elem, &cl);
		} else if (ieq(f->name, f->name_len, "transfer-encoding")) {
			has_te = true;
			each(f->value, f->value_len, te_elem, &te);
		} else if (ieq(f->name, f->name_len, "connection")) {
			each(f->value, f->value_len, conn_elem, &cn);
		} else if (ieq(f->name, f->name_len, "host")) {
			hosts++;
		} else if (ieq(f->name, f->name_len, "expect")) {
			if (ieq(f->value, f->value_len, "100-continue")) expect = true;
			else expect_bad = true;
		}
	}
	in->keep_alive = h->minor >= 1 ? !cn.close : cn.keep_alive && !cn.close;
	// Framing a server can't be sure of is refused, and the connection
	// closed (RFC 9112, 6.3): what a proxy before it reads differently is
	// how requests are smuggled.
	if (hosts > 1 || (h->minor >= 1 && hosts == 0)) {
		in->error = 400;
	} else if (has_te) {
		if (has_cl || h->minor == 0 || te.empty || te.n == 0) in->error = 400;
		else if (te.chunked_at != te.n - 1) in->error = 400;  // chunked isn't last: no length
		else if (te.n > 1) in->error = 501;                   // gzip, chunked: not decoded here
		else in->chunked = true;
	} else if (has_cl) {
		if (cl.bad || cl.len < 0) in->error = 400;
		else in->length = cl.len;
	}
	if (!in->error && expect_bad) in->error = 417;
	in->expect_continue = expect && h->minor >= 1;
	if (in->error) in->keep_alive = false;
}

enum { CH_SIZE, CH_DATA, CH_DATA_END, CH_TRAILER, CH_DONE };

int ak_http_chunked_feed(ak_http_chunked *c, const uint8_t *in, size_t n, size_t *used, ak_buf *out, size_t max_body, size_t max_trailer) {
	size_t p = 0;
	const char *b = (const char *)in;
	for (;;) {
		switch (c->state) {
		case CH_SIZE: {
			size_t e, s = p;
			if (!memchr(b + p, '\n', n - p)) {
				*used = p;
				return n - p > 4096 ? 400 : 0;  // a size line has no room for that much
			}
			if (!line(b, n, &p, &e)) return 400;
			uint64_t v = 0;
			size_t i = s, digits = 0;
			for (; i < e; i++) {
				int d;
				char ch = b[i];
				if (ch >= '0' && ch <= '9') d = ch - '0';
				else if ((ch | 0x20) >= 'a' && (ch | 0x20) <= 'f') d = (ch | 0x20) - 'a' + 10;
				else break;
				if (++digits > 15) return 413;
				v = v << 4 | (uint64_t)d;
			}
			if (digits == 0) return 400;
			// What may follow: whitespace, then extensions (; name=value),
			// which nothing here reads.
			while (i < e && (b[i] == ' ' || b[i] == '\t')) i++;
			if (i < e && b[i] != ';') return 400;
			for (; i < e; i++) {
				uint8_t ch = (uint8_t)b[i];
				if ((ch < 0x20 && ch != '\t') || ch == 0x7f) return 400;
			}
			if (v == 0) {
				c->state = CH_TRAILER;
				c->trailer = 0;
			} else {
				if (out->len + v > max_body) return 413;
				c->left = v;
				c->state = CH_DATA;
			}
			break;
		}
		case CH_DATA: {
			size_t k = n - p < c->left ? n - p : (size_t)c->left;
			ak_buf_put(out, in + p, k);
			p += k;
			c->left -= k;
			if (c->left > 0) {
				*used = p;
				return 0;
			}
			c->state = CH_DATA_END;
			break;
		}
		case CH_DATA_END:
			if (p >= n) {
				*used = p;
				return 0;
			}
			if (b[p] == '\n') {
				p++;
			} else if (b[p] == '\r') {
				if (p + 1 >= n) {
					*used = p;
					return 0;
				}
				if (b[p + 1] != '\n') return 400;
				p += 2;
			} else {
				return 400;
			}
			c->state = CH_SIZE;
			break;
		case CH_TRAILER: {
			size_t e, s = p;
			const char *lf = memchr(b + p, '\n', n - p);
			if (!lf) {
				*used = p;
				return c->trailer + (n - p) > max_trailer ? 431 : 0;
			}
			if (!line(b, n, &p, &e)) return 400;
			c->trailer += p - s;
			if (c->trailer > max_trailer) return 431;
			if (e == s) {
				c->state = CH_DONE;
				*used = p;
				return 1;
			}
			// A trailer's field, read and let go: nothing here asks for one.
			size_t k = s;
			while (k < e && tchar((uint8_t)b[k])) k++;
			if (k == s || k >= e || b[k] != ':') return 400;
			break;
		}
		case CH_DONE:
			*used = p;
			return 1;
		}
	}
}

const char *ak_http_reason(int s) {
	switch (s) {
	case 100: return "Continue";
	case 200: return "OK";
	case 201: return "Created";
	case 202: return "Accepted";
	case 203: return "Non-Authoritative Information";
	case 204: return "No Content";
	case 205: return "Reset Content";
	case 206: return "Partial Content";
	case 300: return "Multiple Choices";
	case 301: return "Moved Permanently";
	case 302: return "Found";
	case 303: return "See Other";
	case 304: return "Not Modified";
	case 307: return "Temporary Redirect";
	case 308: return "Permanent Redirect";
	case 400: return "Bad Request";
	case 401: return "Unauthorized";
	case 402: return "Payment Required";
	case 403: return "Forbidden";
	case 404: return "Not Found";
	case 405: return "Method Not Allowed";
	case 406: return "Not Acceptable";
	case 408: return "Request Timeout";
	case 409: return "Conflict";
	case 410: return "Gone";
	case 411: return "Length Required";
	case 412: return "Precondition Failed";
	case 413: return "Content Too Large";
	case 414: return "URI Too Long";
	case 415: return "Unsupported Media Type";
	case 416: return "Range Not Satisfiable";
	case 417: return "Expectation Failed";
	case 418: return "I'm a teapot";
	case 421: return "Misdirected Request";
	case 422: return "Unprocessable Content";
	case 425: return "Too Early";
	case 426: return "Upgrade Required";
	case 428: return "Precondition Required";
	case 429: return "Too Many Requests";
	case 431: return "Request Header Fields Too Large";
	case 451: return "Unavailable For Legal Reasons";
	case 500: return "Internal Server Error";
	case 501: return "Not Implemented";
	case 502: return "Bad Gateway";
	case 503: return "Service Unavailable";
	case 504: return "Gateway Timeout";
	case 505: return "HTTP Version Not Supported";
	}
	return "";
}

void ak_http_date(int64_t t, char out[30]) {
	static const char days[7][4] = {"Thu", "Fri", "Sat", "Sun", "Mon", "Tue", "Wed"};
	static const char months[12][4] = {"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"};
	int64_t d = t >= 0 ? t / 86400 : (t - 86399) / 86400;
	int64_t secs = t - d * 86400;
	int wd = (int)(((d % 7) + 7) % 7);
	// The civil date of day d (Howard Hinnant's days_from_civil, reversed).
	int64_t z = d + 719468;
	int64_t era = (z >= 0 ? z : z - 146096) / 146097;
	int64_t doe = z - era * 146097;
	int64_t yoe = (doe - doe / 1460 + doe / 36524 - doe / 146096) / 365;
	int64_t y = yoe + era * 400;
	int64_t doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
	int64_t mp = (5 * doy + 2) / 153;
	int64_t dd = doy - (153 * mp + 2) / 5 + 1;
	int64_t m = mp < 10 ? mp + 3 : mp - 9;
	if (m <= 2) y++;
	snprintf(out, 30, "%s, %02d %s %04d %02d:%02d:%02d GMT", days[wd], (int)dd, months[m - 1], (int)y, (int)(secs / 3600), (int)(secs / 60 % 60), (int)(secs % 60));
}

bool ak_http_field_ok(const char *name, size_t nn, const char *value, size_t vn) {
	if (nn == 0) return false;
	for (size_t i = 0; i < nn; i++)
		if (!tchar((uint8_t)name[i])) return false;
	for (size_t i = 0; i < vn; i++) {
		uint8_t c = (uint8_t)value[i];
		if ((c < 0x20 && c != '\t') || c == 0x7f) return false;
	}
	return true;
}

#define STR(i) ((ak_str *)args[i].p)

static ak_future *done_future(ak_kind k, ak_val v) {
	ak_future *f = ak_future_new(k);
	ak_future_resolve(f, v);
	return f;
}

#if defined(__wasm__)

// A page can't listen: srvOpen's 0 is platform/http's ServerError.unsupported.
static ak_val open_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(args), AK_UNUSED(n);
	return (ak_val){.i = 0};
}
static ak_val zero_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(args), AK_UNUSED(n);
	return (ak_val){0};
}
static ak_val str_task(ak_val *args, uint32_t n) {
	AK_UNUSED(args), AK_UNUSED(n);
	return (ak_val){.p = done_future(AK_K_REF, (ak_val){.p = ak_str_c("a web page can't listen")})};
}
static ak_val void_task(ak_val *args, uint32_t n) {
	AK_UNUSED(args), AK_UNUSED(n);
	return (ak_val){.p = done_future(AK_K_VOID, (ak_val){0})};
}
static ak_val bool_task(ak_val *args, uint32_t n) {
	AK_UNUSED(args), AK_UNUSED(n);
	return (ak_val){.p = done_future(AK_K_INT, (ak_val){.i = 0})};
}
static ak_val strs_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(args), AK_UNUSED(n);
	return (ak_val){.p = ak_str_arr(0)};
}
static ak_val bytes_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(args), AK_UNUSED(n);
	return (ak_val){.p = ak_bytes_new(NULL, 0)};
}

const ak_lib_entry ak_std_http[] = {
	{"http.srvOpen", open_fn},
	{"http.srvListen", str_task},
	{"http.srvPort", zero_fn},
	{"http.srvClose", void_task},
	{"http.srvWait", void_task},
	{"http.srvRequest", strs_fn},
	{"http.srvBody", bytes_fn},
	{"http.srvReply", zero_fn},
	{"http.srvStart", zero_fn},
	{"http.srvWrite", bool_task},
	{"http.srvEnd", zero_fn},
	{NULL, NULL},
};

#else

// The VM's closures' invoke (vm_int.h): a closure compiled to C, passed
// as an async fn, returns its task's future.
ak_val ak_vm_closure_invoke(ak_closure *c, ak_val *args, uint32_t nargs);

#define MAX_FIELDS 100
#define LOW_WATER (64 * 1024)  // a streamed reply's next piece is asked for below it
#define LINGER_NS (2 * INT64_C(1000000000))
#define READ_HEAD 16384
#define READ_BODY 65536

typedef struct srv srv;

// A request read whole, handed to the main thread.
typedef struct {
	int64_t id;
	char *method, *path, *query, *remote;
	uint32_t nfields;
	char **fields;  // name, value...: names lower-case, a repeated one's values joined
	uint8_t *body;
	size_t body_len;
	bool head, http10, keep_alive;
} ireq;

static void ireq_free(ireq *r) {
	if (!r) return;
	ak_free(r->method);
	ak_free(r->path);
	ak_free(r->query);
	ak_free(r->remote);
	for (uint32_t i = 0; i < 2 * r->nfields; i++) ak_free(r->fields[i]);
	ak_free(r->fields);
	ak_free(r->body);
	ak_free(r);
}

// ---- The server's thread ----

typedef enum { C_IDLE, C_HEAD, C_BODY, C_BUSY, C_LINGER } cstate;

typedef struct {
	ak_sock fd;
	uint32_t slot;
	uint64_t serial;
	cstate state;
	char remote[64];
	ak_buf in;       // read, not consumed
	size_t scan;     // where ak_http_head_end goes on
	ak_buf out;      // to write, from out_off
	size_t out_off;
	int64_t since;   // ns: a head's first byte; the body's last progress; the wait's start
	int64_t wsince;  // ns: the last write's progress
	bool first;      // no request on it yet
	// The request being read, then answered.
	int64_t id;
	ireq *req;
	ak_http_info info;
	ak_http_chunked ch;
	uint64_t body_left;
	ak_buf body;
	bool close_after, ending, streaming, notify, peer_eof, shut;
	int64_t linger_until;
	// TLS: the session, whether its handshake is done, what it wants.
	ak_tls *tls;
	bool tls_open;
	int twant;
	// What its thread's poller watches it for, and whether that's to be
	// looked at again this turn (it's on the thread's dirty list).
	uint8_t watched;
	bool dirty;
} conn;

enum { CMD_OUT, CMD_CLOSE, CMD_ABORT };
enum { OUT_END = 1, OUT_CLOSE = 2, OUT_NOTIFY = 4, OUT_ABORT = 8 };

typedef struct cmd {
	struct cmd *next;
	int kind;
	int64_t id;
	uint8_t *data;
	size_t len;
	unsigned flags;
} cmd;

typedef struct msg msg;
typedef struct wl wl;

// The tokens a thread's poller's events carry: its waker's, its
// listener's, and each connection's, by its slot.
enum { TOK_WAKE, TOK_LISTEN, TOK_CONN };

typedef struct {
	// Set before the thread starts.
	srv *s;  // the main thread's (a loop's: its own), posted back (never read here)
	int64_t handle;
	char *host;
	int port;
	size_t max_header, max_body, max_conns;
	int64_t header_ns, read_ns, idle_ns;
	int64_t tls_conf;
	// The queue the main thread fills (under mu), and what wakes the
	// thread for it.
	ak_mutex mu;
	cmd *head, *tail;
	ak_waker wake;
	// The thread's own.
	ak_sock listener;
	conn **slots;
	uint32_t nslots;
	AK_VEC(uint32_t) free_slots;
	uint32_t nconns;
	uint64_t serial;
	int64_t seq;
	ak_idmap byid;
	bool closing;
	int64_t accept_pause;  // ns: accepting again after running out of descriptors
	ak_http_field fields[MAX_FIELDS];
	// What tells the thread which sockets are ready (sock.h), and what
	// it watches the waker and the listener for.
	ak_poller *poller;
	uint8_t wake_watched, listen_watched;
	// The connections something happened to this turn (their slots):
	// what they're watched for, and when they time out, looked at
	// before the thread waits. The rest wait as they were.
	AK_VEC(uint32_t) dirty;
	// TLS connections whose sessions hold what they've read: read again
	// without waiting.
	AK_VEC(uint32_t) again;
	// ns: when the soonest of the connections' waits may end (0: none):
	// the thread looks at every connection's then, not at every turn.
	int64_t next_sweep;
	// A server's loop's (with workers): its thread runs the loop as well,
	// its messages made ready there, its commands its own.
	wl *w;
	// The loop its server's on (the main thread's, or a loop's whose
	// handler served): where its thread posts, and what its connections
	// hold.
	ak_loop *home;
	bool reuseport;        // its socket bound with SO_REUSEPORT, beside the other loops'
	bool shared_listener;  // the group's one socket: the main thread closes it
	bool done_sent;        // M_DONE made ready
	// Its thread's (without workers): the turn's messages, posted at its
	// end as one.
	AK_VEC(msg *) batch;
} io;

typedef enum { M_LISTEN, M_REQUEST, M_WROTE, M_GONE, M_DONE } msg_kind;

struct msg {
	msg_kind kind;
	srv *s;
	int64_t id;
	int port;
	char *error;
	ireq *req;
};

static void on_msg(void *p);

// post hands the server a message: a loop's makes it ready there; the
// thread's goes with the turn's others (post_batch).
static void post(io *x, msg_kind k, int64_t id, int port, char *error, ireq *r) {
	msg *m = ak_alloc(sizeof *m);
	*m = (msg){k, x->s, id, port, error, r};
	if (x->w) ak_ready(on_msg, m);
	else ak_vec_push(&x->batch, m);
}

typedef struct {
	uint32_t n;
	msg *m[];
} mbatch;

static void on_batch(void *p) {
	mbatch *b = p;
	for (uint32_t i = 0; i < b->n; i++) on_msg(b->m[i]);
	ak_free(b);
}

// post_batch posts the turn's messages to the main thread: one post for
// them all (one lock, at most one wake), in order. last: x's last, after
// which the main thread may let x go: nothing of x is read after it.
static void post_batch(io *x, bool last) {
	uint32_t n = x->batch.len;
	if (n == 0) return;
	msg *one = NULL;
	mbatch *b = NULL;
	if (n == 1) {
		one = x->batch.data[0];
	} else {
		b = ak_alloc(sizeof *b + sizeof(msg *) * n);
		b->n = n;
		memcpy(b->m, x->batch.data, sizeof(msg *) * n);
	}
	x->batch.len = 0;
	if (last || x->batch.cap > 4096) ak_vec_free(&x->batch);
	if (one) ak_loop_post(x->home, on_msg, one);
	else ak_loop_post(x->home, on_batch, b);
}

static char *dup_n(const char *s, size_t n) {
	char *d = ak_alloc(n + 1);
	memcpy(d, s, n);
	d[n] = 0;
	return d;
}

static void put_s(ak_buf *b, const char *s) { ak_buf_put(b, s, strlen(s)); }

static void conn_buf_trim(ak_buf *b) {
	if (b->len == 0 && b->cap > 4 * READ_BODY) ak_buf_free(b);
}

// touch puts c on the turn's dirty list: what it's watched for, and its
// deadline, are looked at again before the thread waits.
static void touch(io *x, conn *c) {
	if (c->dirty) return;
	c->dirty = true;
	ak_vec_push(&x->dirty, c->slot);
}

static void close_conn(io *x, conn *c) {
	if (c->state == C_BUSY && c->id) post(x, M_GONE, c->id, 0, NULL, NULL);
	if (c->id) ak_idmap_del(&x->byid, c->id);
	if (c->tls) ak_tls_layer->close(c->tls);
	if (x->poller) ak_poller_forget(x->poller, c->fd, TOK_CONN + c->slot, &c->watched, true);
	ak_sock_close(c->fd);
	ak_buf_free(&c->in);
	ak_buf_free(&c->out);
	ak_buf_free(&c->body);
	ireq_free(c->req);
	x->slots[c->slot] = NULL;
	ak_vec_push(&x->free_slots, c->slot);
	x->nconns--;
	ak_free(c);
	if (x->w) ak_sched_unhold();  // its own
	else ak_loop_unhold(x->home);
}

// linger closes c's writing side once what it has to write is out, then
// reads what comes for a moment and throws it away: closing a socket
// with bytes unread makes the system send a reset, which can lose the
// reply the client hasn't read yet.
static void linger(conn *c, int64_t now) {
	c->state = C_LINGER;
	c->in.len = 0;
	c->linger_until = now + LINGER_NS;
	if (c->out_off >= c->out.len) {
		if (c->tls && c->tls_open) ak_tls_layer->shutdown(c->tls);
		shutdown(c->fd, AK_SHUT_WR);
		c->shut = true;
	}
}

// fail answers a request that can't be read with status, and closes.
static void fail(conn *c, int status, int64_t now) {
	const char *why = ak_http_reason(status);
	char head[256];
	int n = snprintf(head, sizeof head, "HTTP/1.1 %d %s\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Length: %zu\r\nConnection: close\r\n\r\n%s\n", status, why, strlen(why) + 1, why);
	if (c->out_off == c->out.len) c->wsince = now;
	ak_buf_put(&c->out, head, (size_t)n);
	ireq_free(c->req);
	c->req = NULL;
	linger(c, now);
}

// split_target puts the target's path and query in r: origin-form
// (/a?b), absolute-form (http://host/a?b, which a proxy sends), or *
// for OPTIONS. false for another.
static bool split_target(const ak_http_head *h, ireq *r) {
	const char *t = h->target;
	size_t n = h->target_len;
	if (n == 1 && t[0] == '*') {
		if (!(h->method_len == 7 && memcmp(h->method, "OPTIONS", 7) == 0)) return false;
		r->path = dup_n("*", 1);
		r->query = dup_n("", 0);
		return true;
	}
	if (t[0] != '/') {
		size_t skip;
		if (n >= 7 && ieq(t, 7, "http://")) skip = 7;
		else if (n >= 8 && ieq(t, 8, "https://")) skip = 8;
		else return false;
		while (skip < n && t[skip] != '/' && t[skip] != '?') skip++;
		t += skip;
		n -= skip;
	}
	const char *q = memchr(t, '?', n);
	size_t pn = q ? (size_t)(q - t) : n;
	r->path = pn ? dup_n(t, pn) : dup_n("/", 1);
	r->query = q ? dup_n(q + 1, n - pn - 1) : dup_n("", 0);
	return true;
}

// fields_of puts h's fields in r, by lower-case name: a repeated one's
// values joined by ", " (RFC 9110, 5.3), a cookie's by "; ".
static void fields_of(const ak_http_head *h, ireq *r) {
	r->fields = ak_alloc(sizeof(char *) * 2 * (h->nfields ? h->nfields : 1));
	for (uint32_t i = 0; i < h->nfields; i++) {
		const ak_http_field *f = &h->fields[i];
		char *name = dup_n(f->name, f->name_len);
		for (size_t k = 0; k < f->name_len; k++) name[k] = (char)lower((uint8_t)name[k]);
		uint32_t j = 0;
		while (j < r->nfields && strcmp(r->fields[2 * j], name) != 0) j++;
		if (j < r->nfields) {
			const char *sep = strcmp(name, "cookie") == 0 ? "; " : ", ";
			char *old = r->fields[2 * j + 1];
			size_t on = strlen(old);
			char *v = ak_alloc(on + 2 + f->value_len + 1);
			memcpy(v, old, on);
			memcpy(v + on, sep, 2);
			memcpy(v + on + 2, f->value, f->value_len);
			r->fields[2 * j + 1] = v;
			ak_free(old);
			ak_free(name);
			continue;
		}
		r->fields[2 * r->nfields] = name;
		r->fields[2 * r->nfields + 1] = dup_n(f->value, f->value_len);
		r->nfields++;
	}
}

static void consume(ak_buf *b, size_t n) {
	memmove(b->data, b->data + n, b->len - n);
	b->len -= n;
}

// advance reads what c's buffer holds as far as it goes: a request
// whole is posted, and c waits for its reply. false: c was closed.
static bool advance(io *x, conn *c, int64_t now) {
	for (;;) {
		switch (c->state) {
		case C_IDLE:
		case C_HEAD: {
			if (c->state == C_IDLE) {
				// Empty lines before a request are let go (RFC 9112, 2.2).
				size_t k = 0;
				while (k < c->in.len && (c->in.data[k] == '\n' || (c->in.data[k] == '\r' && k + 1 < c->in.len && c->in.data[k + 1] == '\n'))) k += c->in.data[k] == '\r' ? 2 : 1;
				if (k) consume(&c->in, k);
				if (c->in.len == 0 || (c->in.len == 1 && c->in.data[0] == '\r')) {
					if (c->peer_eof) {
						close_conn(x, c);
						return false;
					}
					conn_buf_trim(&c->in);
					return true;
				}
				c->state = C_HEAD;
				c->since = now;
				c->scan = 0;
			}
			size_t end = ak_http_head_end((const char *)c->in.data, c->in.len, &c->scan);
			if (!end || end > x->max_header) {
				if (end || c->in.len > x->max_header) {
					fail(c, memchr(c->in.data, '\n', c->in.len) ? 431 : 414, now);
					return true;
				}
				if (c->peer_eof) {
					close_conn(x, c);
					return false;
				}
				return true;
			}
			ak_http_head h = {.fields = x->fields, .cap = MAX_FIELDS};
			int err = ak_http_parse_head((const char *)c->in.data, end, &h);
			ak_http_info info;
			if (!err) {
				ak_http_interpret(&h, &info);
				err = info.error;
			}
			if (err) {
				fail(c, err, now);
				return true;
			}
			ireq *r = ak_alloc(sizeof *r);
			if (!split_target(&h, r)) {
				ireq_free(r);
				fail(c, 400, now);
				return true;
			}
			r->method = dup_n(h.method, h.method_len);
			r->remote = dup_n(c->remote, strlen(c->remote));
			r->head = info.head;
			r->http10 = h.minor == 0;
			r->keep_alive = info.keep_alive;
			fields_of(&h, r);
			c->req = r;
			c->info = info;
			consume(&c->in, end);
			c->scan = 0;
			if (info.length > 0 && (uint64_t)info.length > x->max_body) {
				fail(c, 413, now);
				return true;
			}
			c->body_left = info.length > 0 ? (uint64_t)info.length : 0;
			c->ch = (ak_http_chunked){0};
			c->body.len = 0;
			if (info.expect_continue && (info.chunked || info.length > 0) && c->in.len == 0) {
				if (c->out_off == c->out.len) c->wsince = now;
				put_s(&c->out, "HTTP/1.1 100 Continue\r\n\r\n");
			}
			c->state = C_BODY;
			c->since = now;
			break;
		}
		case C_BODY: {
			if (c->info.chunked) {
				size_t used = 0;
				int r = ak_http_chunked_feed(&c->ch, c->in.data, c->in.len, &used, &c->body, x->max_body, x->max_header);
				consume(&c->in, used);
				if (r > 1) {
					fail(c, r, now);
					return true;
				}
				if (r == 0) {
					if (c->peer_eof) {
						close_conn(x, c);
						return false;
					}
					return true;
				}
			} else {
				size_t k = c->in.len < c->body_left ? c->in.len : (size_t)c->body_left;
				ak_buf_put(&c->body, c->in.data, k);
				consume(&c->in, k);
				c->body_left -= k;
				if (c->body_left > 0) {
					if (c->peer_eof) {
						close_conn(x, c);
						return false;
					}
					return true;
				}
			}
			// Whole: the main thread's now.
			ireq *r = c->req;
			c->req = NULL;
			r->body = c->body.data;
			r->body_len = c->body.len;
			c->body = (ak_buf){0};
			c->id = (x->handle << 40) | (++x->seq & ((INT64_C(1) << 40) - 1));
			r->id = c->id;
			ak_idmap_put(&x->byid, c->id, c);
			c->state = C_BUSY;
			c->close_after = !r->keep_alive;
			c->ending = c->streaming = c->notify = false;
			post(x, M_REQUEST, c->id, 0, NULL, r);
			return true;
		}
		case C_BUSY:
			return true;
		case C_LINGER:
			c->in.len = 0;
			return true;
		}
	}
}

// finish follows a reply written whole: the connection's next request,
// or its end.
static bool finish(io *x, conn *c, int64_t now) {
	ak_idmap_del(&x->byid, c->id);
	c->id = 0;
	c->ending = c->streaming = c->notify = false;
	if (c->close_after || x->closing) {
		linger(c, now);
		return true;
	}
	c->state = C_IDLE;
	c->first = false;
	c->since = now;
	return advance(x, c, now);
}

// flush writes what c has to write, as far as the socket takes it.
// false: c was closed.
static bool flush(io *x, conn *c, int64_t now) {
	while (c->out_off < c->out.len) {
		size_t left = c->out.len - c->out_off;
		if (c->tls) {
			if (!c->tls_open) return true;  // after the handshake
			int w = ak_tls_layer->write(c->tls, c->out.data + c->out_off, left);
			if (w == AK_TLS_FAIL) {
				close_conn(x, c);
				return false;
			}
			if (w <= 0) break;
			c->out_off += (size_t)w;
			c->wsince = now;
			continue;
		}
		int chunk = left > (1u << 30) ? (1 << 30) : (int)left;
		int w = (int)send(c->fd, (const char *)c->out.data + c->out_off, chunk, AK_SEND_FLAGS);
		if (w < 0) {
			int e = ak_sock_err();
			if (AK_SOCK_INTR(e)) continue;
			if (AK_SOCK_AGAIN(e)) break;
			close_conn(x, c);
			return false;
		}
		c->out_off += (size_t)w;
		c->wsince = now;
	}
	if (c->out_off == c->out.len) {
		c->out.len = c->out_off = 0;
		conn_buf_trim(&c->out);
	} else if (c->out_off > c->out.len / 2) {
		consume(&c->out, c->out_off);
		c->out_off = 0;
	}
	size_t pending = c->out.len - c->out_off;
	if (c->state == C_BUSY && c->notify && pending <= LOW_WATER) {
		c->notify = false;
		post(x, M_WROTE, c->id, 0, NULL, NULL);
	}
	if (pending) return true;
	if (c->state == C_BUSY && c->ending) return finish(x, c, now);
	if (c->state == C_LINGER && !c->shut) {
		if (c->tls && c->tls_open) ak_tls_layer->shutdown(c->tls);
		shutdown(c->fd, AK_SHUT_WR);
		c->shut = true;
		c->linger_until = now + LINGER_NS;
	}
	return true;
}

// readable reads what came. false: c was closed.
static bool readable(io *x, conn *c, int64_t now) {
	size_t want = c->state == C_BODY ? READ_BODY : READ_HEAD;
	if (c->state == C_BUSY || c->state == C_IDLE || c->state == C_HEAD) {
		// A head (and what's pipelined behind a request in flight) is
		// kept to the header limit.
		size_t room = x->max_header + 1 > c->in.len ? x->max_header + 1 - c->in.len : 0;
		if (room < want) want = room;
		if (want == 0) return true;
	}
	ak_buf_reserve(&c->in, want);
	int r;
	if (c->tls) {
		if (!c->tls_open) {
			// The handshake first: a client that fails it is let go.
			c->twant = ak_tls_layer->handshake(c->tls);
			if (c->twant == AK_TLS_FAIL) {
				close_conn(x, c);
				return false;
			}
			if (c->twant != AK_TLS_DONE) return true;
			c->tls_open = true;
			if (c->out_off < c->out.len && !flush(x, c, now)) return false;
		}
		r = ak_tls_layer->read(c->tls, c->in.data + c->in.len, want);
		if (r == AK_TLS_WANT_READ || r == AK_TLS_WANT_WRITE) return true;
		if (r == AK_TLS_FAIL) {
			close_conn(x, c);
			return false;
		}
		if (r == AK_TLS_EOF) r = 0;
	} else {
		r = (int)recv(c->fd, (char *)c->in.data + c->in.len, (int)want, 0);
	}
	if (r < 0) {
		int e = ak_sock_err();
		if (AK_SOCK_INTR(e) || AK_SOCK_AGAIN(e)) return true;
		close_conn(x, c);
		return false;
	}
	if (r == 0) {
		c->peer_eof = true;
		// A client that left while its reply streams: its handler stops.
		// One that only closed its side (shutdown) still gets a reply
		// that comes whole.
		if (c->state == C_BUSY && c->streaming) {
			close_conn(x, c);
			return false;
		}
		if (c->state == C_LINGER && c->shut) {
			close_conn(x, c);
			return false;
		}
		return c->state == C_BUSY || c->state == C_LINGER ? true : advance(x, c, now);
	}
	if (c->state == C_LINGER) return true;  // thrown away
	c->in.len += (size_t)r;
	if (c->state == C_BODY) c->since = now;
	if (c->state == C_BUSY) return true;
	return advance(x, c, now);
}

// deadline is when c's wait ends (0: never).
static int64_t deadline(io *x, conn *c) {
	if (c->out_off < c->out.len) return c->wsince + x->read_ns;  // a client that doesn't read
	switch (c->state) {
	case C_IDLE: return c->since + (c->first ? x->header_ns : x->idle_ns);
	case C_HEAD: return c->since + x->header_ns;
	case C_BODY: return c->since + x->read_ns;
	case C_BUSY: return 0;
	case C_LINGER: return c->linger_until;
	}
	return 0;
}

// timed_out ends a wait that's gone on too long. false: c was closed.
static bool timed_out(io *x, conn *c, int64_t now) {
	if (c->out_off >= c->out.len && (c->state == C_HEAD || c->state == C_BODY)) {
		fail(c, 408, now);
		return flush(x, c, now);
	}
	close_conn(x, c);
	return false;
}

static void wake(io *x) { ak_waker_wake(&x->wake); }

static void accept_all(io *x, int64_t now) {
	while (x->nconns < x->max_conns) {
		struct sockaddr_storage a;
		socklen_t al = sizeof a;
		ak_sock s = accept(x->listener, (struct sockaddr *)&a, &al);
		if (s == AK_BAD_SOCK) {
			int e = ak_sock_err();
			if (AK_SOCK_INTR(e)) continue;
#if defined(_WIN32)
			if (e == WSAECONNRESET) continue;
			if (e == WSAEMFILE || e == WSAENOBUFS) x->accept_pause = now + 100000000;
#else
			if (e == ECONNABORTED) continue;
			if (e == EMFILE || e == ENFILE || e == ENOBUFS || e == ENOMEM) x->accept_pause = now + 100000000;
#endif
			return;
		}
		ak_sock_no_inherit(s);
		ak_sock_nonblocking(s);
		int one = 1;
		setsockopt(s, IPPROTO_TCP, TCP_NODELAY, (const char *)&one, sizeof one);
		ak_sock_nosigpipe(s);
		conn *c = ak_alloc(sizeof *c);
		c->fd = s;
		c->state = C_IDLE;
		c->first = true;
		c->since = now;
		c->serial = ++x->serial;
		ak_sock_address((struct sockaddr *)&a, c->remote, sizeof c->remote);
		if (x->free_slots.len) {
			c->slot = x->free_slots.data[--x->free_slots.len];
		} else {
			c->slot = x->nslots++;
			x->slots = ak_realloc(x->slots, sizeof(conn *) * x->nslots);
		}
		x->slots[c->slot] = c;
		x->nconns++;
		if (x->tls_conf) {
			char err[300];
			c->tls = ak_tls_layer->open(x->tls_conf, true, NULL, s, NULL, NULL, err, sizeof err);
			c->twant = AK_TLS_WANT_READ;
		}
		touch(x, c);
		// An open connection is work that posts back (its requests): a
		// test's loop waits for it rather than deciding nothing's left.
		ak_loop_hold(x->home);
	}
}

// commands takes the main thread's commands and does them.
static void commands(io *x, int64_t now) {
	ak_mutex_lock(&x->mu);
	cmd *q = x->head;
	x->head = x->tail = NULL;
	ak_mutex_unlock(&x->mu);
	while (q) {
		cmd *k = q;
		q = q->next;
		if (k->kind == CMD_CLOSE || k->kind == CMD_ABORT) {
			x->closing = true;
			if (x->listener != AK_BAD_SOCK) {
				// A shared one stays open: this thread's poller forgets it.
				if (x->poller) ak_poller_forget(x->poller, x->listener, TOK_LISTEN, &x->listen_watched, false);
				if (!x->shared_listener) ak_sock_close(x->listener);
				x->listener = AK_BAD_SOCK;
			}
			// Closing: what waits for a request goes now, what answers one
			// once its reply is out. Aborting: everything now.
			for (uint32_t i = 0; i < x->nslots; i++) {
				conn *c = x->slots[i];
				if (!c) continue;
				if (k->kind == CMD_ABORT || c->state != C_BUSY) close_conn(x, c);
				else c->close_after = true;  // its reply's end closes it
			}
		} else {
			conn *c = ak_idmap_get(&x->byid, k->id);
			if (c) touch(x, c);
			if (!c || c->state != C_BUSY) {
				if (k->flags & OUT_NOTIFY) post(x, M_GONE, k->id, 0, NULL, NULL);
			} else if (k->flags & OUT_ABORT) {
				close_conn(x, c);
			} else {
				if (c->out_off == c->out.len) c->wsince = now;
				ak_buf_put(&c->out, k->data, k->len);
				if (k->flags & OUT_CLOSE) c->close_after = true;
				if (k->flags & OUT_END) c->ending = true;
				else c->streaming = true;
				if (k->flags & OUT_NOTIFY) c->notify = true;
				flush(x, c, now);
			}
		}
		ak_free(k->data);
		ak_free(k);
	}
}

// listen_now opens the listening socket: NULL, or why it can't.
static char *listen_now(io *x) {
#if defined(_WIN32)
	if (!ak_sock_startup()) return dup_n("no sockets (WSAStartup)", 23);
#endif
	struct addrinfo hints = {0}, *res = NULL;
	hints.ai_family = AF_UNSPEC;
	hints.ai_socktype = SOCK_STREAM;
	hints.ai_flags = AI_PASSIVE | AI_NUMERICSERV;
	char port[16];
	snprintf(port, sizeof port, "%d", x->port);
	int g = getaddrinfo(x->host[0] ? x->host : NULL, port, &hints, &res);
	if (g != 0 || !res) {
		char buf[256];
		snprintf(buf, sizeof buf, "no such address (%s)", gai_strerror(g));
		return dup_n(buf, strlen(buf));
	}
	int last = 0;
	// IPv4 first: "localhost" is 127.0.0.1 too, which every client tries.
	for (int pass = 0; pass < 2 && x->listener == AK_BAD_SOCK; pass++) {
		for (struct addrinfo *a = res; a; a = a->ai_next) {
			if ((pass == 0) != (a->ai_family == AF_INET)) continue;
			ak_sock s = socket(a->ai_family, a->ai_socktype, a->ai_protocol);
			if (s == AK_BAD_SOCK) {
				last = ak_sock_err();
				continue;
			}
			ak_sock_no_inherit(s);
			int one = 1, zero = 0;
#if !defined(_WIN32)
			// A server started again binds while its last connections wait
			// out TIME_WAIT. (Windows's SO_REUSEADDR would let another
			// process take the port; its default binds as this does.)
			setsockopt(s, SOL_SOCKET, SO_REUSEADDR, &one, sizeof one);
#else
			AK_UNUSED(one);
#endif
#if defined(SO_REUSEPORT) && (defined(__linux__) || defined(__ANDROID__))
			// A server's loops each bind the port: Linux spreads the
			// connections between their sockets.
			if (x->reuseport) setsockopt(s, SOL_SOCKET, SO_REUSEPORT, &one, sizeof one);
#endif
			if (a->ai_family == AF_INET6) setsockopt(s, IPPROTO_IPV6, IPV6_V6ONLY, (const char *)&zero, sizeof zero);
			if (bind(s, a->ai_addr, (socklen_t)a->ai_addrlen) != 0 || listen(s, SOMAXCONN) != 0) {
				last = ak_sock_err();
				ak_sock_close(s);
				continue;
			}
			ak_sock_nonblocking(s);
			struct sockaddr_storage got;
			socklen_t gl = sizeof got;
			getsockname(s, (struct sockaddr *)&got, &gl);
			x->port = got.ss_family == AF_INET6 ? ntohs(((struct sockaddr_in6 *)&got)->sin6_port) : ntohs(((struct sockaddr_in *)&got)->sin_port);
			x->listener = s;
			break;
		}
	}
	freeaddrinfo(res);
	if (x->listener != AK_BAD_SOCK) return NULL;
	const char *why;
	char other[128];
#if defined(_WIN32)
	switch (last) {
	case WSAEADDRINUSE: why = "the port is in use"; break;
	case WSAEADDRNOTAVAIL: why = "the address isn't this computer's"; break;
	case WSAEACCES: why = "not allowed"; break;
	default: snprintf(other, sizeof other, "error %d", last); why = other;
	}
#else
	switch (last) {
	case EADDRINUSE: why = "the port is in use"; break;
	case EADDRNOTAVAIL: why = "the address isn't this computer's"; break;
	case EACCES:
	case EPERM: why = "not allowed (a port below 1024 needs privileges)"; break;
	default: snprintf(other, sizeof other, "%s", ak_strerror(last, (char[128]){0}, 128)); why = other;
	}
#endif
	return dup_n(why, strlen(why));
}

static void loop_work(wl *w);
static bool loop_finished(io *x);
static ak_loop *loop_of(wl *w);

// io_close lets go of x's sockets' state once its connections are
// closed: its listener (unless the group's), its slots.
static void io_close(io *x) {
	if (x->listener != AK_BAD_SOCK) {
		if (x->poller) ak_poller_forget(x->poller, x->listener, TOK_LISTEN, &x->listen_watched, false);
		if (!x->shared_listener) ak_sock_close(x->listener);
	}
	x->listener = AK_BAD_SOCK;
	ak_poller_free(x->poller);
	x->poller = NULL;
	x->wake_watched = x->listen_watched = 0;
	ak_free(x->slots);
	x->slots = NULL;
	x->nslots = 0;
	ak_vec_free(&x->free_slots);
	ak_vec_free(&x->dirty);
	ak_vec_free(&x->again);
	ak_idmap_free(&x->byid);
}

// timeout_ms is poll's wait until soonest (0: none, -1).
static int timeout_ms(int64_t soonest, int64_t now) {
	if (!soonest) return -1;
	int64_t d = soonest - now;
	if (d <= 0) return 0;
	if (d > INT64_C(3600000000000)) return 3600000;
	return (int)((d + 999999) / 1000000);
}

// reading reports whether c reads what comes: not once its client has
// ended, nor past the header limit while a request is answered (what's
// pipelined behind it waits), nor while it lingers before its end is
// sent.
static bool reading(io *x, conn *c) {
	return !c->peer_eof && (c->state != C_BUSY || c->in.len <= x->max_header) && (c->state != C_LINGER || c->shut);
}

// settle looks at the turn's dirty connections: what each is watched
// for (its handshake's way, reading, what it has to write), whether its
// session holds what it read, and when its wait ends.
static void settle(io *x) {
	for (uint32_t i = 0; i < x->dirty.len; i++) {
		conn *c = x->slots[x->dirty.data[i]];
		if (!c || !c->dirty) continue;
		c->dirty = false;
		unsigned want = 0;
		bool r = reading(x, c);
		if (c->tls && !c->tls_open) {
			want = c->twant == AK_TLS_WANT_WRITE ? AK_POUT : AK_PIN;
		} else {
			if (r) want |= AK_PIN;
			if (c->out_off < c->out.len) want |= AK_POUT;
			if (r && c->tls && ak_tls_layer->pending(c->tls)) ak_vec_push(&x->again, c->slot);
		}
		if (!ak_poller_set(x->poller, c->fd, TOK_CONN + c->slot, &c->watched, want)) {
			// The system won't watch it (out of memory): it goes.
			close_conn(x, c);
			continue;
		}
		int64_t d = deadline(x, c);
		if (d && (!x->next_sweep || d < x->next_sweep)) x->next_sweep = d;
	}
	x->dirty.len = 0;
}

// sweep ends the waits that have gone on too long, and finds when the
// next one may.
static void sweep(io *x, int64_t now) {
	int64_t next = 0;
	for (uint32_t i = 0; i < x->nslots; i++) {
		conn *c = x->slots[i];
		if (!c) continue;
		int64_t d = deadline(x, c);
		if (d && d <= now) {
			touch(x, c);  // its deadline's found again as it settles
			timed_out(x, c, now);
		} else if (d && (!next || d < next)) {
			next = d;
		}
	}
	x->next_sweep = next;
}

// ready does what c's events say: it reads, or (a hangup only) closes,
// and writes what it has.
static void ready(io *x, conn *c, bool in, bool out, bool hup, int64_t now) {
	touch(x, c);
	// TLS: the handshake goes on whichever way the socket's ready.
	if (c->tls && !c->tls_open && (in || out || hup)) in = true;
	if (in || hup) {
		if (c->peer_eof) {
			// Only a hangup is left to say, and nothing reads: it's gone
			// (else it's said again and again).
			if (!out) {
				close_conn(x, c);
				return;
			}
		} else if (!readable(x, c, now)) {
			return;
		}
	}
	if (c->out_off < c->out.len) flush(x, c, now);
}

// io_run does x's I/O until it's done: its thread's, until it's closed
// and its connections are; a loop's, the loop's work too (what's posted
// to it, its timers, the tasks made ready: the handlers), until neither
// has anything left (loop_finished).
static void io_run(io *x) {
	enum { NEV = 256 };
	ak_pevent ev[NEV];
	if (!x->poller) x->poller = ak_poller_new();
	ak_poller_set(x->poller, ak_waker_fd(&x->wake), TOK_WAKE, &x->wake_watched, AK_PIN);
	int64_t now = ak_now_ns();
	commands(x, now);
	for (;;) {
		if (x->w) {
			// The loop's turn: what came, then the replies it made, written
			// at once.
			loop_work(x->w);
			now = ak_now_ns();
			commands(x, now);
			if (x->closing && x->nconns == 0 && !x->done_sent) {
				io_close(x);
				x->done_sent = true;
				post(x, M_DONE, 0, 0, NULL, NULL);
				// Its I/O is done; what's left is the loop's: its poller a
				// waker's only.
				x->poller = ak_poller_new();
				ak_poller_set(x->poller, ak_waker_fd(&x->wake), TOK_WAKE, &x->wake_watched, AK_PIN);
				continue;
			}
			if (loop_finished(x)) break;
		} else {
			post_batch(x, false);
			if (x->closing && x->nconns == 0) break;
		}
		if (x->next_sweep && now >= x->next_sweep) sweep(x, now);
		settle(x);
		// The listener, while there's room for another connection.
		int64_t soonest = x->next_sweep;
		if (x->listener != AK_BAD_SOCK) {
			bool room = x->nconns < x->max_conns;
			bool accepting = room && now >= x->accept_pause;
			if (room && !accepting && (!soonest || x->accept_pause < soonest)) soonest = x->accept_pause;
			ak_poller_set(x->poller, x->listener, TOK_LISTEN, &x->listen_watched, accepting ? AK_PIN : 0);
		}
		if (x->again.len) soonest = now;
		if (x->w) {
			// The loop's: work waiting runs without a wait; else its next
			// timer's due.
			int64_t at;
			if (ak_sched_has_ready() || ak_loop_has_posted(loop_of(x->w))) soonest = now;
			else if (ak_loop_next_timer(loop_of(x->w), &at) && (!soonest || at < soonest)) soonest = at;
		}
		int n = ak_poller_wait(x->poller, ev, NEV, timeout_ms(soonest, now));
		now = ak_now_ns();
		if (n < 0) {
			// A descriptor that went bad under it: start over with what's
			// there (closed ones are gone from the poller).
			continue;
		}
		for (int i = 0; i < n; i++) {
			uint32_t t = ev[i].token;
			if (t == TOK_WAKE) {
				ak_waker_drain(&x->wake);
				commands(x, now);
			} else if (t == TOK_LISTEN) {
				if (x->listener != AK_BAD_SOCK) accept_all(x, now);
			} else if (t - TOK_CONN < x->nslots) {
				// A command or an event before it may have closed it (an
				// accept may have put another in its slot: a stray event
				// for that one reads or writes nothing).
				conn *c = x->slots[t - TOK_CONN];
				if (c) ready(x, c, ev[i].in, ev[i].out, ev[i].hup, now);
			}
		}
		// What sessions held: read without waiting.
		uint32_t na = x->again.len;
		for (uint32_t i = 0; i < na && i < x->again.len; i++) {
			conn *c = x->slots[x->again.data[i]];
			if (c && !c->dirty && c->tls && c->tls_open && reading(x, c)) ready(x, c, true, false, false, now);
		}
		x->again.len = 0;
	}
}

// io_main is a server's thread, without workers.
static void io_main(void *p) {
	io *x = p;
	char *err = listen_now(x);
	post(x, M_LISTEN, 0, x->port, err, NULL);
	if (!err) {
		io_run(x);
		io_close(x);
	}
	// The last post: the main thread may let x go as soon as it has it.
	post(x, M_DONE, 0, 0, NULL, NULL);
	post_batch(x, true);
}

// ---- The main thread ----

typedef struct req {
	int64_t id;
	srv *s;
	ireq *r;
	ak_future *task;   // the dispatch's
	ak_future *write;  // a streamed piece's
	bool replied;      // its head is out (a reply, or a stream's)
	bool streaming, ended, gone, done;
} req;

// A server: the main thread's, whose thread does its I/O; or, with
// workers, the main thread's group of loops (loops) and each loop's own
// (w), whose thread does its I/O and runs its handlers.
struct srv {
	int64_t handle;
	io *io;
	ak_owner *owner;  // the handlers' tasks'
	ak_closure *dispatch;
	int port;
	bool started, closing, aborting, io_done, held;
	ak_future *listen;
	AK_VEC(ak_future *) waiters;  // close's and wait's
	uint64_t timer;
	ak_idmap reqs;
	uint32_t nreqs;
	wl *w;  // a loop's own: its loop
	// A group's: its loops, and how many have ended (or never started).
	wl *loops;
	uint32_t nloops, nended;
	ak_sock shared;  // the loops' one socket, where they share one
	ak_loop *home;   // the loop it was made on, whose its loops' ends are
};

// A server's loop (rfcs/0020): a thread, its scheduler and signal graph,
// its I/O and its own server. The group (the main thread's) starts and
// ends it; the rest is its thread's.
struct wl {
	srv *g;
	uint32_t index;
	io *x;
	ak_loop *loop;
	ak_graph *graph;
	bool running;  // the main thread's: its thread started and not ended
	bool ended;    // its own server is let go
	// The first loop's, for group_listened: why it couldn't listen, the
	// port, and the socket the loops share (where they do).
	char *err;
	int port;
	ak_sock shared;
};

typedef AK_VEC(srv *) srv_vec;

// Each loop's servers: the main thread's, and each server's loop's own.
static srv_vec main_srvs;
static _Atomic int64_t next_handle = 1;

static void srvs_drop(void *p) {
	srv_vec *v = p;
	ak_vec_free(v);
	ak_free(v);
}

static srv_vec *srvs_of(void) {
	ak_loop *l = ak_loop_current();
	if (ak_loop_is_main(l)) return &main_srvs;
	srv_vec *v = ak_loop_slot(l, AK_LOOP_HTTP);
	if (!v) {
		v = ak_alloc(sizeof *v);
		memset(v, 0, sizeof *v);
		ak_loop_set_slot(l, AK_LOOP_HTTP, v, srvs_drop);
	}
	return v;
}

static srv *find_srv(int64_t h) {
	srv_vec *v = srvs_of();
	for (uint32_t i = 0; i < v->len; i++)
		if (v->data[i]->handle == h) return v->data[i];
	return NULL;
}

static void srvs_remove(srv *s) {
	srv_vec *v = srvs_of();
	for (uint32_t i = 0; i < v->len; i++) {
		if (v->data[i] == s) {
			v->data[i] = v->data[--v->len];
			break;
		}
	}
}

static req *find_req(int64_t id) {
	srv *s = find_srv(id >> 40);
	return s ? ak_idmap_get(&s->reqs, id) : NULL;
}

static void send_cmd(srv *s, int kind, int64_t id, ak_buf *data, unsigned flags) {
	if (s->io_done) {
		ak_buf_free(data);
		return;
	}
	cmd *k = ak_alloc(sizeof *k);
	k->kind = kind;
	k->id = id;
	k->flags = flags;
	if (data) {
		k->data = data->data;
		k->len = data->len;
		*data = (ak_buf){0};
	}
	io *x = s->io;
	ak_mutex_lock(&x->mu);
	bool first = !x->head;
	if (x->tail) x->tail->next = k;
	else x->head = k;
	x->tail = k;
	ak_mutex_unlock(&x->mu);
	// The thread takes every command queued when it's woken: one wake for
	// those made before it looks. A loop takes its own each turn.
	if (first && !s->w) wake(x);
}

static void io_free(io *x) {
	if (x->listener != AK_BAD_SOCK && !x->shared_listener) ak_sock_close(x->listener);
	for (uint32_t i = 0; i < x->batch.len; i++) {
		ireq_free(x->batch.data[i]->req);
		ak_free(x->batch.data[i]->error);
		ak_free(x->batch.data[i]);
	}
	ak_vec_free(&x->batch);
	ak_poller_free(x->poller);
	ak_free(x->slots);
	ak_vec_free(&x->free_slots);
	ak_vec_free(&x->dirty);
	ak_vec_free(&x->again);
	ak_idmap_free(&x->byid);
	cmd *q = x->head;
	while (q) {
		cmd *n = q->next;
		ak_free(q->data);
		ak_free(q);
		q = n;
	}
	ak_waker_close(&x->wake);
	ak_free(x->host);
	ak_free(x);
}

// srv_free lets s go once its thread has ended and its requests'
// tasks with it: close's and wait's callers go on.
static void srv_maybe_free(srv *s) {
	if (!s->io_done || s->nreqs) return;
	srvs_remove(s);
	if (s->timer) ak_timer_cancel(s->timer);
	for (uint32_t i = 0; i < s->waiters.len; i++) {
		ak_future *f = s->waiters.data[i];
		if (f->state == AK_FUT_PENDING) ak_future_resolve(f, (ak_val){0});
		ak_release(f);
	}
	ak_vec_free(&s->waiters);
	ak_idmap_free(&s->reqs);
	if (s->w) {
		// A loop's: its I/O is the loop's, which ends once nothing's left.
		s->w->ended = true;
		s->io->s = NULL;
	} else {
		io_free(s->io);
	}
	ak_release(s->dispatch);
	ak_owner_release(s->owner);
	ak_free(s);
}

static void req_maybe_free(req *q) {
	if (!q->done || q->write) return;
	srv *s = q->s;
	ak_idmap_del(&s->reqs, q->id);
	ireq_free(q->r);
	if (q->task) ak_release(q->task);
	ak_free(q);
	s->nreqs--;
	srv_maybe_free(s);
}

// settle_write answers the piece in flight: written, or not.
static void settle_write(req *q, bool ok) {
	ak_future *f = q->write;
	if (!f) return;
	q->write = NULL;
	if (f->state == AK_FUT_PENDING) ak_future_resolve(f, (ak_val){.i = ok});
	ak_release(f);
	ak_sched_unhold();
}

static void group_abort(srv *g);

// abort stops s at once: its connections closed, its handlers' tasks
// cancelled (their defers run).
static void srv_abort(srv *s) {
	if (s->loops) {
		group_abort(s);
		return;
	}
	if (s->aborting) return;
	s->aborting = s->closing = true;
	if (s->timer) {
		ak_timer_cancel(s->timer);
		s->timer = 0;
	}
	if (!s->started) s->io_done = true;  // no thread to stop
	if (!s->io_done) {
		send_cmd(s, CMD_ABORT, 0, NULL, 0);
		if (!s->held) {
			// Its thread posts its end soon: a test's loop waits for it.
			s->held = true;
			ak_sched_hold();
		}
	}
	if (!ak_owner_disposed(s->owner)) ak_owner_dispose(s->owner);
}

static void owner_gone(void *p) { srv_abort(p); }

static void watch_owner(void *p) { ak_on_cleanup(owner_gone, p); }

static void deadline_cb(void *p) {
	srv *s = p;
	s->timer = 0;
	srv_abort(s);
}

static void task_done(void *p) {
	req *q = p;
	q->done = true;
	// A task that ended without its reply (cancelled, or the reply's
	// stream failed): its connection goes.
	if (!q->ended && !q->gone) {
		q->gone = true;
		send_cmd(q->s, CMD_OUT, q->id, NULL, OUT_ABORT);
	}
	req_maybe_free(q);
}

static void start_task(void *p) {
	req *q = p;
	ak_val arg = {.i = q->id};
	ak_closure *d = q->s->dispatch;
	bool async = d->invoke != ak_vm_closure_invoke || ak_closure_async(d);
	ak_val v = ak_call(d, &arg, 1);
	if (async && !ak_error_pending()) {
		q->task = v.p;
		return;
	}
	q->task = ak_future_new(AK_K_VOID);
	if (ak_error_pending()) ak_future_reject(q->task, ak_error_take());
	else ak_future_resolve(q->task, (ak_val){0});
}

static void on_msg(void *p) {
	msg *m = p;
	srv *s = m->s;
	switch (m->kind) {
	case M_LISTEN:
		s->port = m->port;
		if (s->listen) {
			ak_future *f = s->listen;
			s->listen = NULL;
			if (f->state == AK_FUT_PENDING) ak_future_resolve(f, (ak_val){.p = ak_str_c(m->error ? m->error : "")});
			ak_release(f);
			ak_sched_unhold();
		}
		ak_free(m->error);
		break;
	case M_REQUEST: {
		ireq *r = m->req;
		if (s->aborting) {
			send_cmd(s, CMD_OUT, r->id, NULL, OUT_ABORT);
			ireq_free(r);
			break;
		}
		req *q = ak_alloc(sizeof *q);
		q->id = r->id;
		q->s = s;
		q->r = r;
		ak_idmap_put(&s->reqs, q->id, q);
		s->nreqs++;
		ak_with_owner(s->owner, start_task, q);
		ak_future_wait(q->task, task_done, q);
		break;
	}
	case M_WROTE: {
		req *q = ak_idmap_get(&s->reqs, m->id);
		if (q) {
			settle_write(q, true);
			req_maybe_free(q);  // its task may have ended meanwhile
		}
		break;
	}
	case M_GONE: {
		req *q = ak_idmap_get(&s->reqs, m->id);
		if (!q) break;
		q->gone = true;
		settle_write(q, false);
		if (!q->done && q->task && q->task->state == AK_FUT_PENDING) ak_future_cancel(q->task);
		req_maybe_free(q);
		break;
	}
	case M_DONE: {
		s->io_done = true;
		if (s->held) {
			s->held = false;
			ak_sched_unhold();
		}
		// Every connection is closed: what still runs has no one to
		// answer, and its tasks are cancelled.
		AK_VEC(req *) left = {0};
		for (uint32_t i = 0; i < s->reqs.cap; i++) {
			if (s->reqs.keys[i] <= 0) continue;
			req *q = s->reqs.vals[i];
			q->gone = true;
			settle_write(q, false);
			ak_vec_push(&left, q);
		}
		s->aborting = s->closing = true;
		if (s->timer) {
			ak_timer_cancel(s->timer);
			s->timer = 0;
		}
		if (!ak_owner_disposed(s->owner)) ak_owner_dispose(s->owner);
		// The last one let go lets s go.
		if (left.len == 0) srv_maybe_free(s);
		for (uint32_t i = 0; i < left.len; i++) req_maybe_free(left.data[i]);
		ak_vec_free(&left);
		break;
	}
	}
	ak_free(m);
}

// ---- A server's loops (with workers) ----

// The loop's thread's.

static void loop_work(wl *w) {
	ak_sched_run_posted();
	ak_loop_run_timers(w->loop);
	while (ak_sched_run()) {
	}
}

// loop_finished reports whether a loop has nothing left: its I/O done,
// its server let go, nothing ready, posted or on its way (what holds
// it: a spawn's, a socket's op), and no timer but the one that gives
// memory back, which goes.
static bool loop_finished(io *x) {
	wl *w = x->w;
	if (!x->done_sent || !w->ended) return false;
	if (ak_sched_has_ready() || ak_loop_has_posted(w->loop) || ak_loop_held(w->loop)) return false;
	ak_loop_cancel_trim(w->loop);
	return !ak_loop_has_timers(w->loop);
}

static ak_loop *loop_of(wl *w) {
	return w->loop;
}

static void loop_wake(void *ctx) {
	io *x = ctx;
	ak_waker_wake(&x->wake);
}

// group_bind binds every loop's socket, on the first loop's thread: its
// own (at the port asked for, or one the system picks), then each
// other's at the same port beside it (SO_REUSEPORT), or, where the
// system wouldn't spread the connections between them, the first's
// shared. NULL, or why it can't.
static char *group_bind(wl *w0) {
	srv *g = w0->g;
#if defined(SO_REUSEPORT) && (defined(__linux__) || defined(__ANDROID__))
	bool reuse = true;
#else
	bool reuse = false;
#endif
	io *x0 = w0->x;
	x0->reuseport = reuse;
	char *err = listen_now(x0);
	if (err) return err;
	if (!reuse) x0->shared_listener = true;
	for (uint32_t i = 1; i < g->nloops; i++) {
		io *x = g->loops[i].x;
		x->port = x0->port;
		if (!reuse) {
			x->listener = x0->listener;
			x->shared_listener = true;
			continue;
		}
		x->reuseport = true;
		err = listen_now(x);
		if (err) return err;
	}
	return NULL;
}

static void group_listened(void *p);
static void loop_ended(void *p);

// loop_main is a server's loop's thread.
static void loop_main(void *p) {
	wl *w = p;
	io *x = w->x;
	ak_loop_enter(w->loop);
	ak_signal_graph_enter(w->graph);
	ak_loop_set_wake(w->loop, loop_wake, x);
	bool ok = true;
	if (w->index == 0) {
		w->err = group_bind(w);
		ok = w->err == NULL;
		w->port = x->port;
		w->shared = ok && x->shared_listener ? x->listener : AK_BAD_SOCK;
		ak_loop_post(w->g->home, group_listened, w);
	}
	if (ok) {
		// Its own server: its owner the handlers' tasks', in its graph.
		srv *s = ak_alloc(sizeof *s);
		memset(s, 0, sizeof *s);
		s->handle = x->handle;
		s->io = x;
		s->w = w;
		s->dispatch = ak_retain(w->g->dispatch);
		s->owner = ak_owner_new();
		ak_owner_retain(s->owner);
		s->started = true;
		s->port = x->port;
		ak_vec_push(srvs_of(), s);
		x->s = s;
		io_run(x);
	}
	// What posts to it is done (it's held while anything is): its wake
	// goes, under its lock, before what it wakes.
	ak_loop_set_wake(w->loop, NULL, NULL);
	io_close(x);
	ak_cycles_end();
	ak_signal_graph_enter(NULL);
	ak_loop *home = w->g->home;
	ak_loop_enter(NULL);
	ak_loop_post(home, loop_ended, w);
}

// What the main thread asks of a loop, posted to it.

static void loop_close(void *p) {
	wl *w = p;
	srv *s = w->x->s;
	if (!s || s->closing) return;
	s->closing = true;
	send_cmd(s, CMD_CLOSE, 0, NULL, 0);
}

static void loop_abort(void *p) {
	wl *w = p;
	srv *s = w->x->s;
	if (s) srv_abort(s);
}

// The main thread's.

static io *io_new(const ak_str *host, int port, const int64_t *l, int64_t tls) {
	io *x = ak_alloc(sizeof *x);
	memset(x, 0, sizeof *x);
	x->host = dup_n(host->data, host->len);
	x->port = port;
	x->max_header = (size_t)l[0];
	x->max_body = (size_t)l[1];
	x->max_conns = (size_t)l[2];
	x->header_ns = l[3] * 1000000;
	x->read_ns = l[4] * 1000000;
	x->idle_ns = l[5] * 1000000;
	x->listener = AK_BAD_SOCK;
	x->tls_conf = tls;
	x->home = ak_loop_current();
	ak_mutex_init(&x->mu);
	return x;
}

// loop_drop lets go of a loop that has ended, or never started.
static void loop_drop(wl *w) {
	srv *g = w->g;
	w->running = false;
	g->nended++;
	if (w->x) {
		io_free(w->x);
		w->x = NULL;
	}
	ak_loop_free(w->loop);
	w->loop = NULL;
	ak_signal_graph_free(w->graph);
	w->graph = NULL;
	ak_free(w->err);
	w->err = NULL;
}

// group_maybe_free lets g go once every loop has ended: close's and
// wait's callers go on.
static void group_maybe_free(srv *g) {
	if (g->nended < g->nloops) return;
	srvs_remove(g);
	if (g->timer) ak_timer_cancel(g->timer);
	if (g->listen) {
		ak_future *f = g->listen;
		g->listen = NULL;
		if (f->state == AK_FUT_PENDING) ak_future_resolve(f, (ak_val){.p = ak_str_c("the server is closed")});
		ak_release(f);
		ak_sched_unhold();
	}
	for (uint32_t i = 0; i < g->waiters.len; i++) {
		ak_future *f = g->waiters.data[i];
		if (f->state == AK_FUT_PENDING) ak_future_resolve(f, (ak_val){0});
		ak_release(f);
	}
	ak_vec_free(&g->waiters);
	if (g->shared != AK_BAD_SOCK) ak_sock_close(g->shared);
	if (g->held) ak_sched_unhold();
	// Closed in its grace: what it owns on the main thread goes too.
	g->aborting = g->closing = true;
	if (!ak_owner_disposed(g->owner)) ak_owner_dispose(g->owner);
	ak_free(g->loops);
	ak_release(g->dispatch);
	ak_owner_release(g->owner);
	ak_free(g);
}

// group_hold holds the main thread while g's loops end: their ends are
// posted to it.
static void group_hold(srv *g) {
	if (g->held) return;
	g->held = true;
	ak_sched_hold();
}

static void group_start(srv *g, uint32_t i) {
	wl *w = &g->loops[i];
	w->running = ak_thread_start(loop_main, w);
	if (!w->running) loop_drop(w);
}

static void group_abort(srv *g) {
	if (g->aborting) return;
	g->aborting = g->closing = true;
	if (g->timer) {
		ak_timer_cancel(g->timer);
		g->timer = 0;
	}
	for (uint32_t i = 0; i < g->nloops; i++) {
		wl *w = &g->loops[i];
		if (w->running) ak_loop_post(w->loop, loop_abort, w);
		else if (!g->started && w->loop) loop_drop(w);  // never to start
	}
	if (g->nended < g->nloops) group_hold(g);
	if (!ak_owner_disposed(g->owner)) ak_owner_dispose(g->owner);
}

static void group_deadline(void *p) {
	srv *g = p;
	g->timer = 0;
	group_abort(g);
}

// group_close: what's being answered is, then each loop ends.
static void group_close(srv *g, int64_t grace) {
	g->closing = true;
	for (uint32_t i = 0; i < g->nloops; i++) {
		wl *w = &g->loops[i];
		if (w->running) ak_loop_post(w->loop, loop_close, w);
	}
	if (g->nended < g->nloops) group_hold(g);
	if (grace <= 0) group_abort(g);
	else g->timer = ak_after(grace * 1000000, group_deadline, g);
}

// group_listened: the first loop has bound every loop's socket, or
// couldn't: the others start (or never will), and listen answers.
static void group_listened(void *p) {
	wl *w0 = p;
	srv *g = w0->g;
	g->port = w0->port;
	char *err = w0->err;
	w0->err = NULL;
	g->shared = w0->shared;
	for (uint32_t i = 1; i < g->nloops; i++) {
		if (err || g->closing) loop_drop(&g->loops[i]);
		else group_start(g, i);
	}
	if (g->listen) {
		ak_future *f = g->listen;
		g->listen = NULL;
		if (f->state == AK_FUT_PENDING) ak_future_resolve(f, (ak_val){.p = ak_str_c(err ? err : "")});
		ak_release(f);
		ak_sched_unhold();
	}
	ak_free(err);
}

static void loop_ended(void *p) {
	wl *w = p;
	srv *g = w->g;
	loop_drop(w);
	group_maybe_free(g);
}

// ---- The builtins ----

#if defined(AK_TEST)
// A C test's dispatch (a closure of C code, which the VM's check would
// refuse as the run time's) is shared as an app's would be.
ak_invoke_fn ak_http_test_shareable;
#endif

// What servers' loops have shared is immortal, never freed (the main
// thread may hold it too, uncounted now): kept here for the program's
// life, where a leak checker sees it.
static ak_mutex shared_mu = AK_MUTEX_INIT;
static AK_VEC(ak_closure *) shared_dispatch;

static void keep_shared(ak_closure *d) {
	ak_mutex_lock(&shared_mu);
	bool have = false;
	for (uint32_t i = 0; i < shared_dispatch.len && !have; i++) have = shared_dispatch.data[i] == d;
	if (!have) ak_vec_push(&shared_dispatch, d);
	ak_mutex_unlock(&shared_mu);
}

static bool dispatch_ok(const ak_closure *c, char *why, size_t n) {
#if defined(AK_TEST)
	if (ak_http_test_shareable && c->invoke == ak_http_test_shareable) return true;
#endif
	return ak_vm_closure_shareable(c, why, n);
}

// open_group makes a server of n loops (rfcs/0020): its dispatch closure
// shared by them all, checked and frozen first.
static ak_val open_group(ak_val *args, const int64_t *l, int64_t tls, uint32_t loops) {
	ak_closure *dispatch = args[0].p;
	char why[300];
	if (!ak_share((ak_val){.p = dispatch}, AK_K_REF, dispatch_ok, why, sizeof why)) {
		ak_throw_msg("the handler can't run on several threads: it holds %s", why);
		return (ak_val){.i = 0};
	}
	keep_shared(dispatch);
	srv *g = ak_alloc(sizeof *g);
	memset(g, 0, sizeof *g);
	g->handle = atomic_fetch_add(&next_handle, 1);
	g->shared = AK_BAD_SOCK;
	g->home = ak_loop_current();
	g->dispatch = ak_retain(dispatch);
	g->nloops = loops;
	g->loops = ak_alloc(sizeof(wl) * loops);
	memset(g->loops, 0, sizeof(wl) * loops);
	bool ok = true;
	for (uint32_t i = 0; i < loops; i++) {
		wl *w = &g->loops[i];
		w->g = g;
		w->index = i;
		w->shared = AK_BAD_SOCK;
		w->x = io_new(STR(1), (int)args[2].i, l, tls);
		w->x->handle = atomic_fetch_add(&next_handle, 1);
		w->x->w = w;
		w->loop = ak_loop_new();
		w->x->home = w->loop;
		w->graph = ak_signal_graph_new();
		if (!ak_waker_open(&w->x->wake)) ok = false;
	}
	g->owner = ak_owner_new();
	ak_owner_retain(g->owner);
	ak_with_owner(g->owner, watch_owner, g);
	ak_vec_push(srvs_of(), g);
	if (!ok) {
		// No way to wake a thread: listening fails as it starts.
		g->io_done = true;
	}
	return (ak_val){.i = g->handle};
}

static ak_val open_fn(ak_val *args, uint32_t n) {
	ak_arr *lim = args[3].p;
	int64_t l[6] = {65536, 16 << 20, 10000, 30000, 30000, 60000};
	for (uint32_t i = 0; i < 6 && i < lim->len; i++)
		if (ak_arr_vals(lim)[i].i > 0) l[i] = ak_arr_vals(lim)[i].i;
	int64_t tls = n > 4 ? args[4].i : 0;
	int64_t workers = n > 5 ? args[5].i : 1;
	if (workers > 1) return open_group(args, l, tls, workers > 4096 ? 4096 : (uint32_t)workers);
	io *x = io_new(STR(1), (int)args[2].i, l, tls);
	bool ok = ak_waker_open(&x->wake);
	srv *s = ak_alloc(sizeof *s);
	memset(s, 0, sizeof *s);
	s->handle = atomic_fetch_add(&next_handle, 1);
	x->s = s;
	x->handle = s->handle;
	s->io = x;
	s->dispatch = ak_retain(args[0].p);
	s->owner = ak_owner_new();
	ak_owner_retain(s->owner);
	ak_with_owner(s->owner, watch_owner, s);
	ak_vec_push(srvs_of(), s);
	if (!ok) {
		// No way to wake a thread: listening fails as it starts.
		s->io_done = true;
	}
	return (ak_val){.i = s->handle};
}

static ak_val listen_group(srv *g) {
	if (g->io_done) {
		group_abort(g);
		group_maybe_free(g);
		return (ak_val){.p = done_future(AK_K_REF, (ak_val){.p = ak_str_c("no way to wake its threads")})};
	}
	g->started = true;
	ak_future *f = ak_future_new(AK_K_REF);
	g->listen = ak_retain(f);
	ak_sched_hold();
	group_start(g, 0);
	if (!g->loops[0].running) {
		// No threads: none of them start.
		g->listen = NULL;
		ak_release(f);
		ak_sched_unhold();
		ak_future_resolve(f, (ak_val){.p = ak_str_c("no threads here")});
		g->started = false;
		group_abort(g);
		group_maybe_free(g);
	}
	return (ak_val){.p = f};
}

static ak_val listen_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	srv *s = find_srv(args[0].i);
	if (!s || s->started) return (ak_val){.p = done_future(AK_K_REF, (ak_val){.p = ak_str_c("the server is closed")})};
	if (s->loops) {
		if (s->closing) {
			group_maybe_free(s);
			return (ak_val){.p = done_future(AK_K_REF, (ak_val){.p = ak_str_c("the server is closed")})};
		}
		return listen_group(s);
	}
	s->started = true;
	if (s->io_done || s->closing) {
		const char *why = s->closing ? "the server is closed" : "no way to wake its thread";
		s->io_done = true;
		srv_abort(s);
		srv_maybe_free(s);
		return (ak_val){.p = done_future(AK_K_REF, (ak_val){.p = ak_str_c(why)})};
	}
	ak_future *f = ak_future_new(AK_K_REF);
	s->listen = ak_retain(f);
	ak_sched_hold();
	if (!ak_thread_start(io_main, s->io)) {
		s->listen = NULL;
		ak_release(f);
		ak_sched_unhold();
		ak_future_resolve(f, (ak_val){.p = ak_str_c("no threads here")});
		s->io_done = true;
		srv_maybe_free(s);
	}
	return (ak_val){.p = f};
}

static ak_val port_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	srv *s = find_srv(args[0].i);
	return (ak_val){.i = s ? s->port : 0};
}

static ak_val close_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	srv *s = find_srv(args[0].i);
	if (!s) return (ak_val){.p = done_future(AK_K_VOID, (ak_val){0})};
	ak_future *f = ak_future_new(AK_K_VOID);
	ak_vec_push(&s->waiters, ak_retain(f));
	if (s->loops) {
		if (!s->closing) {
			if (!s->started) {
				group_abort(s);
				group_maybe_free(s);
			} else {
				group_close(s, args[1].i);
			}
		}
		return (ak_val){.p = f};
	}
	if (!s->closing) {
		if (!s->started) {
			srv_abort(s);
			srv_maybe_free(s);
			return (ak_val){.p = f};
		}
		s->closing = true;
		send_cmd(s, CMD_CLOSE, 0, NULL, 0);
		int64_t grace = args[1].i;
		if (grace <= 0) srv_abort(s);
		else s->timer = ak_after(grace * 1000000, deadline_cb, s);
	}
	return (ak_val){.p = f};
}

static ak_val wait_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	srv *s = find_srv(args[0].i);
	if (!s) return (ak_val){.p = done_future(AK_K_VOID, (ak_val){0})};
	ak_future *f = ak_future_new(AK_K_VOID);
	ak_vec_push(&s->waiters, ak_retain(f));
	return (ak_val){.p = f};
}

static ak_val request_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	req *q = find_req(args[0].i);
	ak_arr *a = ak_str_arr(q ? 4 + 2 * q->r->nfields : 0);
	if (!q) return (ak_val){.p = a};
	ireq *r = q->r;
	ak_str_arr_push(&a, r->method, strlen(r->method));
	ak_str_arr_push(&a, r->path, strlen(r->path));
	ak_str_arr_push(&a, r->query, strlen(r->query));
	ak_str_arr_push(&a, r->remote, strlen(r->remote));
	for (uint32_t i = 0; i < 2 * r->nfields; i++) ak_str_arr_push(&a, r->fields[i], strlen(r->fields[i]));
	return (ak_val){.p = a};
}

static ak_val body_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	req *q = find_req(args[0].i);
	if (!q) return (ak_val){.p = ak_bytes_new(NULL, 0)};
	return (ak_val){.p = ak_bytes_new(q->r->body, q->r->body_len)};
}

// head writes a reply's head into b: its status line, the handler's
// fields, their names canonical (a value's lines each a field of its
// own: several Set-Cookie),
// Date unless it gave one, and the framing: Content-Length, or a
// stream's chunks (an HTTP/1.0 client's: to the connection's end).
// *close says whether the connection ends after it. false, with an
// error thrown, for a status or a field a reply can't have.
static bool head(req *q, int status, ak_arr *fields, bool stream, size_t len, ak_buf *b, bool *close, bool *body) {
	if (status < 200 || status > 999) {
		ak_throw_msg("http: a reply's status is %d: it's 200 to 999 (100 to 199 are the server's)", status);
		return false;
	}
	ireq *r = q->r;
	bool none = status == 204 || status == 304;
	*body = !none && !r->head;
	*close = !r->keep_alive || q->s->closing || (stream && r->http10);
	ak_buf_printf(b, "HTTP/1.1 %d %s\r\n", status, ak_http_reason(status));
	bool date = false;
	for (uint32_t i = 0; i + 1 < fields->len; i += 2) {
		const ak_str *name = ak_arr_vals(fields)[i].p, *value = ak_arr_vals(fields)[i + 1].p;
		if (ieq(name->data, name->len, "content-length") || ieq(name->data, name->len, "transfer-encoding")) continue;
		if (ieq(name->data, name->len, "connection")) {
			conn_ctx cn = {0};
			each(value->data, value->len, conn_elem, &cn);
			if (cn.close) *close = true;
			continue;
		}
		if (ieq(name->data, name->len, "date")) date = true;
		size_t s = 0;
		for (;;) {
			const char *nl = memchr(value->data + s, '\n', value->len - s);
			size_t e = nl ? (size_t)(nl - value->data) : value->len;
			if (!ak_http_field_ok(name->data, name->len, value->data + s, e - s)) {
				ak_throw_msg("http: a reply's field %s can't be sent: a name is letters, digits and !#$%%&'*+-.^_`|~, a value has no control characters", name->data);
				return false;
			}
			// Canonical, as most servers write it: Content-Type.
			for (size_t k = 0; k < name->len; k++) {
				uint8_t c = (uint8_t)name->data[k];
				bool up = k == 0 || name->data[k - 1] == '-';
				ak_buf_u8(b, up && c >= 'a' && c <= 'z' ? (uint8_t)(c - 32) : !up ? lower(c) : c);
			}
			ak_buf_put(b, ": ", 2);
			ak_buf_put(b, value->data + s, e - s);
			ak_buf_put(b, "\r\n", 2);
			if (!nl) break;
			s = e + 1;
		}
	}
	if (!date) {
		char d[30];
		ak_http_date(ak_wall_ns() / 1000000000, d);
		ak_buf_printf(b, "Date: %s\r\n", d);
	}
	if (stream) {
		if (*body && !r->http10) ak_buf_printf(b, "Transfer-Encoding: chunked\r\n");
	} else if (!none) {
		ak_buf_printf(b, "Content-Length: %zu\r\n", len);
	}
	if (*close) ak_buf_printf(b, "Connection: close\r\n");
	else if (r->http10) ak_buf_printf(b, "Connection: keep-alive\r\n");
	ak_buf_put(b, "\r\n", 2);
	return true;
}

static ak_val reply_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	req *q = find_req(args[0].i);
	if (!q || q->replied || q->gone) return (ak_val){0};
	const ak_bytes *data = args[3].p;
	ak_buf b = {0};
	bool close, body;
	if (!head(q, (int)args[1].i, args[2].p, false, data->len, &b, &close, &body)) {
		ak_buf_free(&b);
		return (ak_val){0};
	}
	if (body) ak_buf_put(&b, data->data, data->len);
	q->replied = q->ended = true;
	send_cmd(q->s, CMD_OUT, q->id, &b, OUT_END | (close ? OUT_CLOSE : 0));
	return (ak_val){0};
}

static ak_val start_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	req *q = find_req(args[0].i);
	if (!q || q->replied || q->gone) return (ak_val){.i = 0};
	ak_buf b = {0};
	bool close, body;
	if (!head(q, (int)args[1].i, args[2].p, true, 0, &b, &close, &body)) {
		ak_buf_free(&b);
		return (ak_val){.i = 0};
	}
	q->replied = true;
	if (!body) {
		q->ended = true;
		send_cmd(q->s, CMD_OUT, q->id, &b, OUT_END | (close ? OUT_CLOSE : 0));
		return (ak_val){.i = 0};
	}
	q->streaming = true;
	send_cmd(q->s, CMD_OUT, q->id, &b, close ? OUT_CLOSE : 0);
	return (ak_val){.i = 1};
}

static ak_val write_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	req *q = find_req(args[0].i);
	const ak_bytes *data = args[1].p;
	if (!q || !q->streaming || q->ended || q->gone || q->write) return (ak_val){.p = done_future(AK_K_INT, (ak_val){.i = 0})};
	if (data->len == 0) return (ak_val){.p = done_future(AK_K_INT, (ak_val){.i = 1})};  // an empty chunk would end it
	ak_buf b = {0};
	if (q->r->http10) {
		ak_buf_put(&b, data->data, data->len);
	} else {
		ak_buf_printf(&b, "%x\r\n", (unsigned)data->len);
		ak_buf_put(&b, data->data, data->len);
		ak_buf_put(&b, "\r\n", 2);
	}
	ak_future *f = ak_future_new(AK_K_INT);
	q->write = ak_retain(f);
	ak_sched_hold();
	send_cmd(q->s, CMD_OUT, q->id, &b, OUT_NOTIFY);
	if (q->s->io_done) settle_write(q, false);
	return (ak_val){.p = f};
}

static ak_val end_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	req *q = find_req(args[0].i);
	if (!q || !q->streaming || q->ended || q->gone) return (ak_val){0};
	q->ended = true;
	ak_buf b = {0};
	if (!q->r->http10) ak_buf_put(&b, "0\r\n\r\n", 5);
	send_cmd(q->s, CMD_OUT, q->id, &b, OUT_END | (q->r->http10 ? OUT_CLOSE : 0));
	return (ak_val){0};
}

const ak_lib_entry ak_std_http[] = {
	{"http.srvOpen", open_fn},
	{"http.srvListen", listen_fn},
	{"http.srvPort", port_fn},
	{"http.srvClose", close_fn},
	{"http.srvWait", wait_fn},
	{"http.srvRequest", request_fn},
	{"http.srvBody", body_fn},
	{"http.srvReply", reply_fn},
	{"http.srvStart", start_fn},
	{"http.srvWrite", write_fn},
	{"http.srvEnd", end_fn},
	{NULL, NULL},
};

#endif
