// sock.c: sock.h's sockets, waker and map.
#if defined(__APPLE__)
#define _DARWIN_C_SOURCE
#elif !defined(_WIN32)
#define _POSIX_C_SOURCE 200809L
#define _DEFAULT_SOURCE
#endif

#if !defined(__wasm__)

#include "std/sock.h"
#include "std/tls.h"
#include "base/thread.h"

#include <errno.h>
#include <stdio.h>
#include <string.h>

#if defined(__linux__) || defined(__ANDROID__)
#define AK_EPOLL 1
#include <sys/epoll.h>
#elif defined(__APPLE__) || defined(__FreeBSD__) || defined(__OpenBSD__) || defined(__NetBSD__)
#define AK_KQUEUE 1
#include <sys/event.h>
#include <sys/time.h>
#endif
#if !defined(AK_EPOLL)
#define AK_EPOLL 0
#endif
#if !defined(AK_KQUEUE)
#define AK_KQUEUE 0
#endif

// tls.h's layer: set by tls.c once a TLS configuration is made.
const ak_tls_ops *ak_tls_layer = NULL;

#if defined(_WIN32)
static ak_mutex startup_mu = AK_MUTEX_INIT;
static int started;  // 0 not yet, 1 started, -1 failed
#endif

bool ak_sock_startup(void) {
#if defined(_WIN32)
	ak_mutex_lock(&startup_mu);
	if (!started) {
		WSADATA wd;
		started = WSAStartup(MAKEWORD(2, 2), &wd) == 0 ? 1 : -1;
	}
	bool ok = started == 1;
	ak_mutex_unlock(&startup_mu);
	return ok;
#else
	return true;
#endif
}

void ak_sock_close(ak_sock s) {
#if defined(_WIN32)
	closesocket(s);
#else
	close(s);
#endif
}

int ak_sock_poll(ak_pollfd *p, size_t n, int timeout_ms) {
#if defined(_WIN32)
	return WSAPoll(p, (ULONG)n, timeout_ms);
#else
	return poll(p, (nfds_t)n, timeout_ms);
#endif
}

int ak_sock_err(void) {
#if defined(_WIN32)
	return WSAGetLastError();
#else
	return errno;
#endif
}

void ak_sock_no_inherit(ak_sock s) {
#if defined(_WIN32)
	SetHandleInformation((HANDLE)s, HANDLE_FLAG_INHERIT, 0);
#else
	fcntl(s, F_SETFD, FD_CLOEXEC);
#endif
}

void ak_sock_nonblocking(ak_sock s) {
#if defined(_WIN32)
	u_long nb = 1;
	ioctlsocket(s, FIONBIO, &nb);
#else
	fcntl(s, F_SETFL, fcntl(s, F_GETFL) | O_NONBLOCK);
#endif
}

void ak_sock_nosigpipe(ak_sock s) {
#if defined(SO_NOSIGPIPE)
	int one = 1;
	setsockopt(s, SOL_SOCKET, SO_NOSIGPIPE, &one, sizeof one);
#else
	AK_UNUSED(s);
#endif
}

void ak_sock_address(const struct sockaddr *a, char *out, size_t cap) {
	char ip[INET6_ADDRSTRLEN] = "";
	if (a->sa_family == AF_INET) {
		const struct sockaddr_in *v4 = (const struct sockaddr_in *)a;
		inet_ntop(AF_INET, (void *)&v4->sin_addr, ip, sizeof ip);
		snprintf(out, cap, "%s:%d", ip, ntohs(v4->sin_port));
		return;
	}
	if (a->sa_family == AF_INET6) {
		const struct sockaddr_in6 *v6 = (const struct sockaddr_in6 *)a;
		int port = ntohs(v6->sin6_port);
		const uint8_t *b = (const uint8_t *)&v6->sin6_addr;
		static const uint8_t mapped[12] = {0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff};
		if (memcmp(b, mapped, 12) == 0) {
			snprintf(out, cap, "%d.%d.%d.%d:%d", b[12], b[13], b[14], b[15], port);
			return;
		}
		inet_ntop(AF_INET6, (void *)&v6->sin6_addr, ip, sizeof ip);
		snprintf(out, cap, "[%s]:%d", ip, port);
		return;
	}
	snprintf(out, cap, "?");
}

// ---- The waker ----

bool ak_waker_open(ak_waker *w) {
#if defined(_WIN32)
	w->s = AK_BAD_SOCK;
	if (!ak_sock_startup()) return false;
	ak_sock u = socket(AF_INET, SOCK_DGRAM, 0);
	if (u == INVALID_SOCKET) return false;
	struct sockaddr_in a = {0};
	a.sin_family = AF_INET;
	a.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
	int al = sizeof a;
	if (bind(u, (struct sockaddr *)&a, sizeof a) != 0 || getsockname(u, (struct sockaddr *)&a, &al) != 0 || connect(u, (struct sockaddr *)&a, sizeof a) != 0) {
		closesocket(u);
		return false;
	}
	ak_sock_no_inherit(u);
	ak_sock_nonblocking(u);
	w->s = u;
	return true;
#else
	int fds[2];
	w->r = w->w = -1;
	if (pipe(fds) != 0) return false;
	for (int i = 0; i < 2; i++) {
		fcntl(fds[i], F_SETFD, FD_CLOEXEC);
		fcntl(fds[i], F_SETFL, fcntl(fds[i], F_GETFL) | O_NONBLOCK);
	}
	w->r = fds[0];
	w->w = fds[1];
	return true;
#endif
}

void ak_waker_close(ak_waker *w) {
#if defined(_WIN32)
	if (w->s != AK_BAD_SOCK) closesocket(w->s);
	w->s = AK_BAD_SOCK;
#else
	if (w->r >= 0) close(w->r);
	if (w->w >= 0) close(w->w);
	w->r = w->w = -1;
#endif
}

ak_sock ak_waker_fd(const ak_waker *w) {
#if defined(_WIN32)
	return w->s;
#else
	return w->r;
#endif
}

void ak_waker_wake(ak_waker *w) {
	char b = 1;
#if defined(_WIN32)
	send(w->s, &b, 1, 0);
#else
	ssize_t r;
	do {
		r = write(w->w, &b, 1);
	} while (r < 0 && errno == EINTR);
#endif
}

void ak_waker_drain(ak_waker *w) {
	char buf[256];
#if defined(_WIN32)
	while (recv(w->s, buf, sizeof buf, 0) > 0) {
	}
#else
	while (read(w->r, buf, sizeof buf) > 0) {
	}
#endif
}

// ---- The poller ----

// The list poll() is given (the fallback's, and Windows's): one entry a
// watched socket, found by its token (at[token]: its index + 1).
typedef struct {
	AK_VEC(ak_pollfd) fds;
	AK_VEC(uint32_t) tokens;
	AK_VEC(uint32_t) at;
} plist;

struct ak_poller {
	int fd;  // epoll's or kqueue's; -1: the list
	plist l;
};

ak_poller *ak_poller_new(void) {
	ak_poller *p = ak_alloc(sizeof *p);
	memset(p, 0, sizeof *p);
	p->fd = -1;
#if AK_EPOLL
	p->fd = epoll_create1(EPOLL_CLOEXEC);
#elif AK_KQUEUE
	p->fd = kqueue();
	if (p->fd >= 0) fcntl(p->fd, F_SETFD, FD_CLOEXEC);
#endif
	return p;
}

void ak_poller_free(ak_poller *p) {
	if (!p) return;
#if AK_EPOLL || AK_KQUEUE
	if (p->fd >= 0) close(p->fd);
#endif
	ak_vec_free(&p->l.fds);
	ak_vec_free(&p->l.tokens);
	ak_vec_free(&p->l.at);
	ak_free(p);
}

static short plist_events(unsigned want) { return (short)(((want & AK_PIN) ? POLLIN : 0) | ((want & AK_POUT) ? POLLOUT : 0)); }

static void plist_set(plist *l, ak_sock s, uint32_t token, unsigned want) {
	while (l->at.len <= token) ak_vec_push(&l->at, 0);
	uint32_t i = l->at.data[token];
	if (i) {
		l->fds.data[i - 1].fd = s;
		l->fds.data[i - 1].events = plist_events(want);
		return;
	}
	ak_vec_push(&l->fds, ((ak_pollfd){.fd = s, .events = plist_events(want)}));
	ak_vec_push(&l->tokens, token);
	l->at.data[token] = l->fds.len;
}

static void plist_del(plist *l, uint32_t token) {
	if (token >= l->at.len || !l->at.data[token]) return;
	uint32_t i = l->at.data[token] - 1, last = l->fds.len - 1;
	if (i != last) {
		l->fds.data[i] = l->fds.data[last];
		l->tokens.data[i] = l->tokens.data[last];
		l->at.data[l->tokens.data[i]] = i + 1;
	}
	l->fds.len--;
	l->tokens.len--;
	l->at.data[token] = 0;
}

bool ak_poller_set(ak_poller *p, ak_sock s, uint32_t token, uint8_t *watched, unsigned want) {
	want &= AK_PIN | AK_POUT;
	unsigned was = *watched & (AK_PIN | AK_POUT);
	if ((*watched & AK_PWATCHED) && was == want) return true;
	if (!want) {
		ak_poller_forget(p, s, token, watched, false);
		return true;
	}
	if (p->fd < 0) {
		plist_set(&p->l, s, token, want);
		*watched = (uint8_t)(AK_PWATCHED | want);
		return true;
	}
#if AK_EPOLL
	struct epoll_event e = {.events = ((want & AK_PIN) ? EPOLLIN : 0) | ((want & AK_POUT) ? EPOLLOUT : 0), .data.u32 = token};
	int r = epoll_ctl(p->fd, (*watched & AK_PWATCHED) ? EPOLL_CTL_MOD : EPOLL_CTL_ADD, s, &e);
	if (r != 0 && errno == ENOENT) r = epoll_ctl(p->fd, EPOLL_CTL_ADD, s, &e);
	if (r != 0 && errno == EEXIST) r = epoll_ctl(p->fd, EPOLL_CTL_MOD, s, &e);
	if (r != 0) {
		*watched = 0;
		return false;
	}
#elif AK_KQUEUE
	struct kevent ch[2];
	int n = 0;
	void *ud = (void *)(uintptr_t)token;
	if ((want ^ was) & AK_PIN) EV_SET(&ch[n++], s, EVFILT_READ, (want & AK_PIN) ? EV_ADD : EV_DELETE, 0, 0, ud);
	if ((want ^ was) & AK_POUT) EV_SET(&ch[n++], s, EVFILT_WRITE, (want & AK_POUT) ? EV_ADD : EV_DELETE, 0, 0, ud);
	if (!(*watched & AK_PWATCHED)) {
		// Nothing of it's watched yet: only what's wanted is added.
		n = 0;
		if (want & AK_PIN) EV_SET(&ch[n++], s, EVFILT_READ, EV_ADD, 0, 0, ud);
		if (want & AK_POUT) EV_SET(&ch[n++], s, EVFILT_WRITE, EV_ADD, 0, 0, ud);
	}
	for (int i = 0; i < n; i++) {
		// One at a time: a delete of what isn't there (ENOENT) doesn't
		// stop an add.
		if (kevent(p->fd, &ch[i], 1, NULL, 0, NULL) != 0 && !(ch[i].flags & EV_DELETE)) {
			*watched = 0;
			return false;
		}
	}
#endif
	*watched = (uint8_t)(AK_PWATCHED | want);
	return true;
}

void ak_poller_forget(ak_poller *p, ak_sock s, uint32_t token, uint8_t *watched, bool closing) {
	if (!(*watched & AK_PWATCHED)) return;
	unsigned was = *watched & (AK_PIN | AK_POUT);
	*watched = 0;
	if (p->fd < 0) {
		plist_del(&p->l, token);
		return;
	}
	if (closing) return;  // closing it forgets it
#if AK_EPOLL
	AK_UNUSED(was);
	struct epoll_event e = {0};
	epoll_ctl(p->fd, EPOLL_CTL_DEL, s, &e);
#elif AK_KQUEUE
	struct kevent ch;
	if (was & AK_PIN) {
		EV_SET(&ch, s, EVFILT_READ, EV_DELETE, 0, 0, NULL);
		kevent(p->fd, &ch, 1, NULL, 0, NULL);
	}
	if (was & AK_POUT) {
		EV_SET(&ch, s, EVFILT_WRITE, EV_DELETE, 0, 0, NULL);
		kevent(p->fd, &ch, 1, NULL, 0, NULL);
	}
#else
	AK_UNUSED(s), AK_UNUSED(was);
#endif
}

int ak_poller_wait(ak_poller *p, ak_pevent *ev, int cap, int timeout_ms) {
	if (cap <= 0) return 0;
	if (p->fd < 0) {
		plist *l = &p->l;
		int r = ak_sock_poll(l->fds.data, l->fds.len, timeout_ms);
		if (r < 0) return AK_SOCK_INTR(ak_sock_err()) ? 0 : -1;
		int n = 0;
		for (uint32_t i = 0; i < l->fds.len && n < cap; i++) {
			short rv = l->fds.data[i].revents;
			if (!rv) continue;
			ev[n++] = (ak_pevent){.token = l->tokens.data[i], .in = (rv & POLLIN) != 0, .out = (rv & POLLOUT) != 0, .hup = (rv & (POLLHUP | POLLERR | POLLNVAL)) != 0};
		}
		return n;
	}
#if AK_EPOLL
	struct epoll_event es[256];
	int r = epoll_wait(p->fd, es, cap < 256 ? cap : 256, timeout_ms);
	if (r < 0) return errno == EINTR ? 0 : -1;
	for (int i = 0; i < r; i++) {
		uint32_t e = es[i].events;
		ev[i] = (ak_pevent){.token = es[i].data.u32, .in = (e & EPOLLIN) != 0, .out = (e & EPOLLOUT) != 0, .hup = (e & (EPOLLHUP | EPOLLERR)) != 0};
	}
	return r;
#elif AK_KQUEUE
	struct kevent ks[256];
	struct timespec ts, *t = NULL;
	if (timeout_ms >= 0) {
		ts.tv_sec = timeout_ms / 1000;
		ts.tv_nsec = (long)(timeout_ms % 1000) * 1000000L;
		t = &ts;
	}
	int r = kevent(p->fd, NULL, 0, ks, cap < 256 ? cap : 256, t);
	if (r < 0) return errno == EINTR ? 0 : -1;
	int n = 0;
	for (int i = 0; i < r; i++) {
		struct kevent *k = &ks[i];
		uint32_t token = (uint32_t)(uintptr_t)k->udata;
		if (k->flags & EV_ERROR) {
			ev[n++] = (ak_pevent){.token = token, .hup = true};
			continue;
		}
		// A read's end (EV_EOF) is read as one: what's left first.
		if (k->filter == EVFILT_READ) ev[n++] = (ak_pevent){.token = token, .in = true};
		else if (k->filter == EVFILT_WRITE) ev[n++] = (ak_pevent){.token = token, .out = true, .hup = (k->flags & EV_EOF) != 0};
	}
	return n;
#else
	AK_UNUSED(ev), AK_UNUSED(timeout_ms);
	return -1;
#endif
}

// ---- The map ----

static uint32_t id_hash(int64_t k) {
	uint64_t x = (uint64_t)k * 0x9e3779b97f4a7c15ull;
	return (uint32_t)(x >> 32);
}

void *ak_idmap_get(const ak_idmap *m, int64_t k) {
	if (!m->cap) return NULL;
	for (uint32_t i = id_hash(k) & (m->cap - 1);; i = (i + 1) & (m->cap - 1)) {
		if (m->keys[i] == k) return m->vals[i];
		if (m->keys[i] == 0) return NULL;
	}
}

static void idmap_grow(ak_idmap *m) {
	ak_idmap n = {.cap = m->cap ? m->cap * 2 : 16};
	// Removed entries take room too: a map that churns rehashes at its
	// size, not larger.
	uint32_t live = 0;
	for (uint32_t i = 0; i < m->cap; i++) live += m->keys[i] > 0;
	if (m->cap && live * 4 < m->cap) n.cap = m->cap;
	n.keys = ak_alloc(sizeof(int64_t) * n.cap);
	n.vals = ak_alloc(sizeof(void *) * n.cap);
	for (uint32_t i = 0; i < m->cap; i++)
		if (m->keys[i] > 0) ak_idmap_put(&n, m->keys[i], m->vals[i]);
	ak_free(m->keys);
	ak_free(m->vals);
	*m = n;
}

void ak_idmap_put(ak_idmap *m, int64_t k, void *v) {
	if ((m->used + 1) * 2 > m->cap) idmap_grow(m);
	for (uint32_t i = id_hash(k) & (m->cap - 1);; i = (i + 1) & (m->cap - 1)) {
		if (m->keys[i] == k) {
			m->vals[i] = v;
			return;
		}
		if (m->keys[i] == 0) {
			m->keys[i] = k;
			m->vals[i] = v;
			m->used++;
			return;
		}
	}
}

void ak_idmap_del(ak_idmap *m, int64_t k) {
	if (!m->cap) return;
	for (uint32_t i = id_hash(k) & (m->cap - 1);; i = (i + 1) & (m->cap - 1)) {
		if (m->keys[i] == k) {
			m->keys[i] = -1;
			m->vals[i] = NULL;
			return;
		}
		if (m->keys[i] == 0) return;
	}
}

void ak_idmap_free(ak_idmap *m) {
	ak_free(m->keys);
	ak_free(m->vals);
	*m = (ak_idmap){0};
}

#else

typedef int ak_sock_unused;  // ISO C: a file has a declaration

#endif
