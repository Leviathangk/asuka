// inputs.c: asuka-run -inputs, what each test reads of the world (asuka
// test's kept results, rfcs/0018). A test's result is kept by the code it
// runs; what it reads that isn't code (a file, an environment variable)
// is said as it's read, so the result is kept with what it read then and
// run again when that changes, as Go's test cache does. What can't be
// read again to compare (the network, another program) is said too: the
// result isn't kept.
//
// Each builtin that reads one is wrapped: the wrapper writes a line of
// JSON, then calls the builtin it wraps.
//
//   {"input":"file","path":"…"}   a file or a directory (its listing)
//   {"input":"db","path":"…"}     a SQLite database: its file and its -wal
//   {"input":"env","name":"…"}    an environment variable
//   {"input":"environ"}           the whole environment
//   {"input":"opaque","what":"…"} the network, a process: not kept
#include "testing.h"

#include <stdio.h>
#include <string.h>

enum { IN_PATH, IN_PATH_DB, IN_ENV, IN_ENVIRON, IN_OPAQUE };

typedef struct {
	const char *name;
	int kind;
	ak_builtin_fn orig;
} wrapped;

static wrapped W[] = {
	{"fs.listNames", IN_PATH},
	{"fs.statInfo", IN_PATH},
	{"fs.walkInfo", IN_PATH},
	{"fs.exists", IN_PATH},
	{"fs.readFile", IN_PATH},
	{"fs.readFileText", IN_PATH},
	{"fs.fileOpen", IN_PATH},
	{"fs.copyFile", IN_PATH},
	{"fs.readLinkPath", IN_PATH},
	{"archive.scanFile", IN_PATH},
	{"archive.entryFile", IN_PATH},
	{"archive.extractFile", IN_PATH},
	{"compress.inflateFile", IN_PATH},
	{"compress.deflateFile", IN_PATH},
	{"sqlite.openConn", IN_PATH_DB},
	{"os.env", IN_ENV},
	{"os.environList", IN_ENVIRON},
	{"net.tcpConnect", IN_OPAQUE},
	{"net.tcpListen", IN_OPAQUE},
	{"net.udpConnect", IN_OPAQUE},
	{"net.udpOpen", IN_OPAQUE},
	{"net.serveStart", IN_OPAQUE},
	{"net.lookupHost", IN_OPAQUE},
	{"net.lookupAddr", IN_OPAQUE},
	{"net.lookupCanonical", IN_OPAQUE},
	{"net.lookupRecords", IN_OPAQUE},
	{"http.srvListen", IN_OPAQUE},
	{"http.srvStart", IN_OPAQUE},
	{"command.procSpawn", IN_OPAQUE},
};

enum { NW = sizeof W / sizeof W[0] };

static void put_str(const char *s, size_t n) {
	ak_str *str = ak_str_new(s, n);
	ak_str *j = ak_json_encode((ak_val){.p = str}, "s", NULL, 0);
	fwrite(j->data, 1, j->len, stdout);
	ak_release(j);
	ak_release(str);
}

static const ak_str *str_arg(ak_val *args, uint32_t n) {
	if (n == 0 || !args[0].p) return NULL;
	const ak_obj *o = args[0].p;
	return o->tag == AK_TAG_STR ? args[0].p : NULL;
}

static ak_val call(int i, ak_val *args, uint32_t n) {
	const wrapped *w = &W[i];
	// Only these take a string first: the others' first argument may be a
	// number (net.udpConnect's handle), no pointer to look at.
	const ak_str *s = w->kind == IN_PATH || w->kind == IN_PATH_DB || w->kind == IN_ENV ? str_arg(args, n) : NULL;
	switch (w->kind) {
	case IN_PATH_DB:
		// A database in memory reads nothing.
		if (!s || s->len == 0 || strcmp(s->data, ":memory:") == 0) break;
		printf("{\"input\":\"db\",\"path\":");
		put_str(s->data, s->len);
		printf("}\n");
		break;
	case IN_PATH:
		if (s) {
			printf("{\"input\":\"file\",\"path\":");
			put_str(s->data, s->len);
			printf("}\n");
		}
		break;
	case IN_ENV:
		if (s) {
			printf("{\"input\":\"env\",\"name\":");
			put_str(s->data, s->len);
			printf("}\n");
		}
		break;
	case IN_ENVIRON:
		printf("{\"input\":\"environ\"}\n");
		break;
	case IN_OPAQUE:
		printf("{\"input\":\"opaque\",\"what\":\"%s\"}\n", w->name);
		break;
	}
	fflush(stdout);
	return w->orig(args, n);
}

// One function per wrapped builtin: a builtin is a plain C function.
#define WRAP(i) \
	static ak_val wrap##i(ak_val *args, uint32_t n) { return call(i, args, n); }
WRAP(0) WRAP(1) WRAP(2) WRAP(3) WRAP(4) WRAP(5) WRAP(6) WRAP(7) WRAP(8) WRAP(9)
WRAP(10) WRAP(11) WRAP(12) WRAP(13) WRAP(14) WRAP(15) WRAP(16) WRAP(17) WRAP(18) WRAP(19)
WRAP(20) WRAP(21) WRAP(22) WRAP(23) WRAP(24) WRAP(25) WRAP(26) WRAP(27) WRAP(28)

static const ak_builtin_fn wrappers[] = {
	wrap0, wrap1, wrap2, wrap3, wrap4, wrap5, wrap6, wrap7, wrap8, wrap9,
	wrap10, wrap11, wrap12, wrap13, wrap14, wrap15, wrap16, wrap17, wrap18, wrap19,
	wrap20, wrap21, wrap22, wrap23, wrap24, wrap25, wrap26, wrap27, wrap28,
};

_Static_assert(sizeof wrappers / sizeof wrappers[0] == NW, "a wrapper for each wrapped builtin");

void ak_inputs_init(void) {
	for (int i = 0; i < NW; i++) {
		W[i].orig = ak_builtin_find(W[i].name);
		if (W[i].orig) ak_builtin_register(W[i].name, wrappers[i]);
	}
}
