#include "rt/sched.h"
#include "base/thread.h"

// ---- Loops ----
//
// A loop is a thread's queues (rfcs/0020): its ready ring, what other
// threads post to it, its timers and the work it waits for. The main
// thread's is the first, made with the program, and the one every thread
// that runs no loop of its own (spawn's workers, a server's I/O thread)
// posts to; a server's loops each have one, on a thread of its own,
// which runs it (ak_loop_enter).

typedef struct { ak_cb cb; void *ctx; } item;

typedef struct timer {
	uint64_t id;
	int64_t at;
	ak_cb cb;
	void *ctx;
} timer;

struct ak_loop {
	// The ready ring: the loop's thread's only.
	struct {
		item *items;
		uint32_t head, len, cap;
	} ready;
	// Posted callbacks, from any thread, under post_mu.
	ak_mutex post_mu;
	AK_VEC(item) posted, running;
	void (*wake)(void *ctx);  // asks the loop's thread to run what's posted
	void *wake_ctx;
	void (*wake_host)(void);  // the main loop's: the host's post callback
	ak_cond post_cond;
	bool post_cond_ready;
	int holds;  // under post_mu
	int running_posted;  // the loop's thread's
	// Timers, under timer_mu: a min-heap on at (then id).
	ak_mutex timer_mu;
	ak_cond timer_cond;
	AK_VEC(timer) timers;
	uint64_t next_timer_id;
	bool timer_thread_started;
	bool expired_posted;
	bool trim_armed;
	bool main;  // the main thread's: its timers are the timer thread's or the host's
	void *slots[AK_LOOP_NSLOTS];
	void (*slot_drop[AK_LOOP_NSLOTS])(void *p);
};

static ak_loop main_loop = {.post_mu = AK_MUTEX_INIT, .timer_mu = AK_MUTEX_INIT, .main = true};
static AK_TLS ak_loop *cur = &main_loop;

ak_loop *ak_loop_current(void) { return cur; }
ak_loop *ak_loop_main(void) { return &main_loop; }
bool ak_loop_is_main(const ak_loop *l) { return l == &main_loop; }

ak_loop *ak_loop_new(void) {
	ak_loop *l = ak_alloc(sizeof *l);
	memset(l, 0, sizeof *l);
	ak_mutex_init(&l->post_mu);
	ak_mutex_init(&l->timer_mu);
	ak_cond_init(&l->post_cond);
	l->post_cond_ready = true;
	return l;
}

void *ak_loop_slot(ak_loop *l, int key) { return l->slots[key]; }

void ak_loop_set_slot(ak_loop *l, int key, void *p, void (*drop)(void *p)) {
	l->slots[key] = p;
	l->slot_drop[key] = drop;
}

void ak_loop_free(ak_loop *l) {
	if (!l || l == &main_loop) return;
	for (int i = 0; i < AK_LOOP_NSLOTS; i++)
		if (l->slots[i] && l->slot_drop[i]) l->slot_drop[i](l->slots[i]);
	ak_free(l->ready.items);
	ak_vec_free(&l->posted);
	ak_vec_free(&l->running);
	ak_vec_free(&l->timers);
	ak_mutex_destroy(&l->post_mu);
	ak_mutex_destroy(&l->timer_mu);
	ak_cond_destroy(&l->post_cond);
	ak_free(l);
}

ak_loop *ak_loop_enter(ak_loop *l) {
	ak_loop *was = cur;
	cur = l ? l : &main_loop;
	return was;
}

void ak_loop_set_wake(ak_loop *l, void (*wake)(void *ctx), void *ctx) {
	ak_mutex_lock(&l->post_mu);
	l->wake = wake;
	l->wake_ctx = ctx;
	ak_mutex_unlock(&l->post_mu);
}

// ---- The ready queue: a ring of callbacks ----

void ak_ready(ak_cb cb, void *ctx) {
	ak_loop *l = cur;
	if (l->ready.len == l->ready.cap) {
		uint32_t c = l->ready.cap ? l->ready.cap * 2 : 64;
		item *n = ak_alloc(sizeof(item) * c);
		for (uint32_t i = 0; i < l->ready.len; i++) n[i] = l->ready.items[(l->ready.head + i) % l->ready.cap];
		ak_free(l->ready.items);
		l->ready.items = n;
		l->ready.head = 0;
		l->ready.cap = c;
	}
	l->ready.items[(l->ready.head + l->ready.len) % l->ready.cap] = (item){cb, ctx};
	l->ready.len++;
}

bool ak_sched_has_ready(void) { return cur->ready.len > 0; }

static void arm_trim(ak_loop *l);

bool ak_sched_run(void) {
	ak_loop *l = cur;
	bool ran = false;
	while (l->ready.len) {
		item it = l->ready.items[l->ready.head];
		l->ready.head = (l->ready.head + 1) % l->ready.cap;
		l->ready.len--;
		it.cb(it.ctx);
		ran = true;
	}
	if (ran) arm_trim(l);
	return ran;
}

// ---- Posted callbacks, from any thread ----

static void hold_of(ak_loop *l, int d) {
	ak_mutex_lock(&l->post_mu);
	l->holds += d;
	if (d < 0 && l->post_cond_ready) ak_cond_broadcast(&l->post_cond);
	ak_mutex_unlock(&l->post_mu);
}

void ak_sched_hold(void) { hold_of(cur, 1); }
void ak_sched_unhold(void) { hold_of(cur, -1); }
void ak_loop_hold(ak_loop *l) { hold_of(l, 1); }

void ak_loop_unhold(ak_loop *l) {
	hold_of(l, -1);
	// A loop that waits for its holds to go (a server's, ending) is
	// woken to see it.
	if (l != &main_loop) ak_loop_wake(l);
}

bool ak_loop_held(ak_loop *l) {
	ak_mutex_lock(&l->post_mu);
	bool h = l->holds > 0;
	ak_mutex_unlock(&l->post_mu);
	return h;
}

bool ak_sched_held(void) { return ak_loop_held(cur); }

void ak_sched_wait_posted(void) {
	ak_loop *l = cur;
	ak_mutex_lock(&l->post_mu);
	if (!l->post_cond_ready) {
		ak_cond_init(&l->post_cond);
		l->post_cond_ready = true;
	}
	while (l->posted.len == 0 && l->holds > 0) ak_cond_wait(&l->post_cond, &l->post_mu);
	ak_mutex_unlock(&l->post_mu);
}

static void host_wake(void *ctx) {
	ak_loop *l = ctx;
	if (l->wake_host) l->wake_host();
}

void ak_sched_set_wake(void (*wake)(void)) {
	// The host's post callback, without a context: the main loop's.
	ak_loop *l = &main_loop;
	ak_mutex_lock(&l->post_mu);
	l->wake_host = wake;
	l->wake = wake ? host_wake : NULL;
	l->wake_ctx = l;
	ak_mutex_unlock(&l->post_mu);
}

void ak_loop_wake(ak_loop *l) {
	ak_mutex_lock(&l->post_mu);
	void (*w)(void *) = l->wake;
	void *c = l->wake_ctx;
	ak_mutex_unlock(&l->post_mu);
	if (w) w(c);
}

void ak_sched_wake(void) { ak_loop_wake(cur); }

void ak_loop_post(ak_loop *l, ak_cb cb, void *ctx) {
	ak_mutex_lock(&l->post_mu);
	bool first = l->posted.len == 0;
	ak_vec_push(&l->posted, ((item){cb, ctx}));
	if (l->post_cond_ready) ak_cond_broadcast(&l->post_cond);
	void (*w)(void *) = l->wake;
	void *c = l->wake_ctx;
	if (!l->main) {
		// A server's loop is woken under its lock: one that's ending lets
		// its wake go (ak_loop_set_wake, NULL) under it too, so a post
		// never wakes what's gone.
		if (first && w) w(c);
		ak_mutex_unlock(&l->post_mu);
		return;
	}
	ak_mutex_unlock(&l->post_mu);
	if (first && w) w(c);
}

void ak_post(ak_cb cb, void *ctx) { ak_loop_post(cur, cb, ctx); }

bool ak_loop_has_posted(ak_loop *l) {
	ak_mutex_lock(&l->post_mu);
	bool any = l->posted.len > 0;
	ak_mutex_unlock(&l->post_mu);
	return any;
}

// run_nested runs what's posted when a posted callback had the host run
// them again (a modal dialog's loop, which handles the host's wake): the
// outer run is going through running, so these are taken whole into a
// vector of their own.
static void run_nested(ak_loop *l) {
	for (;;) {
		ak_mutex_lock(&l->post_mu);
		AK_VEC(item) t = {l->posted.data, l->posted.len, l->posted.cap};
		l->posted.data = NULL;
		l->posted.len = l->posted.cap = 0;
		ak_mutex_unlock(&l->post_mu);
		for (uint32_t i = 0; i < t.len; i++) t.data[i].cb(t.data[i].ctx);
		bool done = t.len == 0;
		ak_mutex_lock(&l->post_mu);
		if (!l->posted.data) {  // its buffer back, for the next posts
			l->posted.data = t.data;
			l->posted.cap = t.cap;
			t.data = NULL;
		}
		ak_mutex_unlock(&l->post_mu);
		ak_vec_free(&t);
		if (done) return;
	}
}

void ak_sched_run_posted(void) {
	ak_loop *l = cur;
	if (l->running_posted) {
		run_nested(l);
		ak_sched_run();
		return;
	}
	l->running_posted++;
	for (;;) {
		ak_mutex_lock(&l->post_mu);
		// Swap the queues so callbacks can post again without deadlock.
		AK_VEC(item) t = {l->posted.data, l->posted.len, l->posted.cap};
		l->posted.data = l->running.data;
		l->posted.len = 0;
		l->posted.cap = l->running.cap;
		l->running.data = t.data;
		l->running.len = t.len;
		l->running.cap = t.cap;
		ak_mutex_unlock(&l->post_mu);
		if (l->running.len == 0) break;
		for (uint32_t i = 0; i < l->running.len; i++) l->running.data[i].cb(l->running.data[i].ctx);
		l->running.len = 0;
		// What those callbacks made ready runs before the next batch: a
		// thread that posts as fast as the main thread runs (a busy
		// server's) would otherwise keep the ready queue waiting, and
		// every task that ended with it (its coroutine, what it held)
		// until the posts paused. running is empty, so the ready
		// callbacks run as they would after the loop.
		l->running_posted--;
		ak_sched_run();
		l->running_posted++;
	}
	l->running_posted--;
	ak_sched_run();
}

// ---- Timers ----

static void (*host_schedule)(uint64_t, int64_t);
static void (*host_cancel)(uint64_t);
static bool manual;
static int64_t manual_now;
static int64_t wall_from;  // manual_now as the test began: AK_TEST_EPOCH's
static _Atomic(const char *) test_zone;

int64_t ak_sched_now(void) { return manual ? manual_now : ak_now_ns(); }
bool ak_sched_manual(void) { return manual; }
void ak_sched_set_test_zone(const char *name) { test_zone = name; }
const char *ak_sched_test_zone(void) {
	const char *z = test_zone;
	return z ? z : "UTC";
}
int64_t ak_sched_wall(void) { return manual ? AK_TEST_EPOCH + (manual_now - wall_from) : ak_wall_ns(); }

static bool less(const timer *a, const timer *b) { return a->at < b->at || (a->at == b->at && a->id < b->id); }

static void heap_push(ak_loop *l, timer t) {
	ak_vec_push(&l->timers, t);
	uint32_t i = l->timers.len - 1;
	timer *h = l->timers.data;
	while (i > 0) {
		uint32_t p = (i - 1) / 2;
		if (!less(&h[i], &h[p])) break;
		timer x = h[i];
		h[i] = h[p];
		h[p] = x;
		i = p;
	}
}

static void heap_fix(ak_loop *l, uint32_t i) {
	timer *h = l->timers.data;
	for (;;) {
		uint32_t a = 2 * i + 1, b = a + 1, m = i;
		if (a < l->timers.len && less(&h[a], &h[m])) m = a;
		if (b < l->timers.len && less(&h[b], &h[m])) m = b;
		if (m == i) break;
		timer x = h[i];
		h[i] = h[m];
		h[m] = x;
		i = m;
	}
}

static timer heap_pop(ak_loop *l) {
	timer t = l->timers.data[0];
	l->timers.data[0] = l->timers.data[--l->timers.len];
	if (l->timers.len) heap_fix(l, 0);
	return t;
}

static bool heap_remove(ak_loop *l, uint64_t id, timer *out) {
	timer *h = l->timers.data;
	for (uint32_t i = 0; i < l->timers.len; i++) {
		if (h[i].id != id) continue;
		*out = h[i];
		h[i] = h[--l->timers.len];
		if (i < l->timers.len) {
			heap_fix(l, i);
			// It may also need to move up.
			while (i > 0) {
				uint32_t p = (i - 1) / 2;
				if (!less(&h[i], &h[p])) break;
				timer x = h[i];
				h[i] = h[p];
				h[p] = x;
				i = p;
			}
		}
		return true;
	}
	return false;
}

// run_expired runs, on the loop's thread, every timer that's due. The
// main loop's timer thread only wakes the main thread; it never runs or
// removes a timer, so a cancel on the main thread is final.
static void run_expired(void *arg) {
	ak_loop *l = arg;
	for (;;) {
		ak_mutex_lock(&l->timer_mu);
		l->expired_posted = false;
		if (l->timers.len == 0 || l->timers.data[0].at > ak_sched_now()) {
			if (l->timer_thread_started) ak_cond_signal(&l->timer_cond);
			ak_mutex_unlock(&l->timer_mu);
			return;
		}
		timer t = heap_pop(l);
		ak_mutex_unlock(&l->timer_mu);
		t.cb(t.ctx);
	}
}

void ak_loop_run_timers(ak_loop *l) {
	AK_ASSERT(l == cur);
	run_expired(l);
}

static void timer_thread(void *arg) {
	AK_UNUSED(arg);
	ak_loop *l = &main_loop;
	ak_mutex_lock(&l->timer_mu);
	for (;;) {
		if (l->timers.len == 0 || l->expired_posted) {
			ak_cond_wait(&l->timer_cond, &l->timer_mu);
			continue;
		}
		int64_t now = ak_now_ns();
		if (l->timers.data[0].at > now) {
			ak_cond_wait_ns(&l->timer_cond, &l->timer_mu, l->timers.data[0].at - now);
			continue;
		}
		l->expired_posted = true;
		ak_mutex_unlock(&l->timer_mu);
		ak_loop_post(l, run_expired, l);
		ak_mutex_lock(&l->timer_mu);
	}
}

void ak_sched_set_timer(void (*schedule)(uint64_t, int64_t), void (*cancel)(uint64_t)) {
	host_schedule = schedule;
	host_cancel = cancel;
}

void ak_sched_manual_clock(bool on) {
	manual = on;
	manual_now = 0;
	ak_sched_begin_test();
}

void ak_sched_begin_test(void) {
	wall_from = manual_now;
	test_zone = NULL;
}

uint64_t ak_after(int64_t ns, ak_cb cb, void *ctx) {
	ak_loop *l = cur;
	if (ns < 0) ns = 0;
	ak_mutex_lock(&l->timer_mu);
	uint64_t id = ++l->next_timer_id;
	// Due at now + ns, or (a sleep past int's range) never.
	int64_t now = ak_sched_now();
	timer t = {id, ns > INT64_MAX - now ? INT64_MAX : now + ns, cb, ctx};
	heap_push(l, t);
	// The main loop's timers are a thread's (or the host's); a server's
	// loop waits for its own, its thread's poll timed to the next.
	bool thread = l->main && !manual && !host_schedule;
	if (thread && !l->timer_thread_started) {
		ak_cond_init(&l->timer_cond);
		l->timer_thread_started = ak_thread_start(timer_thread, NULL);
		if (!l->timer_thread_started) ak_panic("ak_after: no timer thread and no host timers");
	}
	if (thread) ak_cond_signal(&l->timer_cond);
	ak_mutex_unlock(&l->timer_mu);
	if (l->main && !manual && host_schedule) host_schedule(id, ns);
	return id;
}

void ak_timer_cancel(uint64_t id) {
	ak_loop *l = cur;
	timer t;
	ak_mutex_lock(&l->timer_mu);
	bool found = heap_remove(l, id, &t);
	ak_mutex_unlock(&l->timer_mu);
	if (found && l->main && host_cancel && !manual) host_cancel(id);
}

void ak_timer_fire(uint64_t id) {
	ak_loop *l = &main_loop;
	timer t;
	ak_mutex_lock(&l->timer_mu);
	bool found = heap_remove(l, id, &t);
	ak_mutex_unlock(&l->timer_mu);
	if (found) t.cb(t.ctx);
}

// ---- Giving memory back ----
//
// A turn of a loop's work that grew its thread's allocator heap (a
// spike: a big file parsed, a long list built) has what it freed given
// back to the system a while later (ak_alloc_trim), as the app goes quiet
// or, if it's still busy, then: an app that stops allocating doesn't keep
// the spike's memory. One timer at a time, armed only when the heap grew
// again, so an idle app isn't woken; none under a test's clock.
#define TRIM_AFTER ((int64_t)2000000000)

static void trim(void *ctx) {
	ak_loop *l = ctx;
	l->trim_armed = false;
	ak_alloc_trim();
}

static void arm_trim(ak_loop *l) {
	if (l->trim_armed || manual || !ak_alloc_grown()) return;
	l->trim_armed = true;
	// The scheduler's own allocation (a timer), not what a test counts.
	uint64_t count = ak_alloc_count, bytes = ak_alloc_bytes;
	ak_after(TRIM_AFTER, trim, l);
	ak_alloc_count = count, ak_alloc_bytes = bytes;
}

bool ak_loop_next_timer(ak_loop *l, int64_t *at) {
	ak_mutex_lock(&l->timer_mu);
	bool any = l->timers.len > 0;
	if (any) *at = l->timers.data[0].at;
	ak_mutex_unlock(&l->timer_mu);
	return any;
}

bool ak_sched_next_timer(int64_t *at) { return ak_loop_next_timer(cur, at); }

void ak_loop_cancel_trim(ak_loop *l) {
	// A loop that's ending: its trim timer, if armed, goes with it.
	ak_mutex_lock(&l->timer_mu);
	for (uint32_t i = 0; i < l->timers.len; i++) {
		if (l->timers.data[i].cb != trim) continue;
		timer t;
		heap_remove(l, l->timers.data[i].id, &t);
		l->trim_armed = false;
		break;
	}
	ak_mutex_unlock(&l->timer_mu);
}

bool ak_loop_has_timers(ak_loop *l) {
	ak_mutex_lock(&l->timer_mu);
	bool any = l->timers.len > 0;
	ak_mutex_unlock(&l->timer_mu);
	return any;
}

void ak_sched_advance(int64_t ns) {
	AK_ASSERT(manual);
	ak_loop *l = cur;
	int64_t until = manual_now + ns;
	for (;;) {
		ak_mutex_lock(&l->timer_mu);
		if (l->timers.len == 0 || l->timers.data[0].at > until) {
			ak_mutex_unlock(&l->timer_mu);
			break;
		}
		timer t = heap_pop(l);
		manual_now = t.at;
		ak_mutex_unlock(&l->timer_mu);
		t.cb(t.ctx);
		ak_sched_run();
	}
	manual_now = until;
}

// ---- Futures ----

struct ak_waiter {
	ak_cb cb;
	void *ctx;
	ak_waiter *next;
};

static void future_drop(ak_opaque *o) {
	ak_future *f = (ak_future *)o;
	if (f->unseen) f->unseen(f->unseen_ctx, f->state == AK_FUT_FAILED && !f->seen ? ak_retain(f->error) : NULL);
	ak_release_val(f->result, (ak_kind)f->kind);
	ak_release(f->error);
	for (ak_waiter *w = f->waiters; w;) {
		ak_waiter *n = w->next;
		ak_free(w);
		w = n;
	}
	if (f->drop_ctx) f->drop_ctx(f->ctx);
}

ak_future *ak_future_new(ak_kind k) {
	ak_future *f = ak_opaque_new(AK_TAG_TASK, sizeof(ak_future), future_drop);
	f->kind = (uint8_t)k;
	return f;
}

static void settle(ak_future *f) {
	// Waiters run from the ready queue, in the order they waited.
	ak_waiter *rev = NULL;
	for (ak_waiter *w = f->waiters; w;) {
		ak_waiter *n = w->next;
		w->next = rev;
		rev = w;
		w = n;
	}
	f->waiters = NULL;
	for (ak_waiter *w = rev; w;) {
		ak_waiter *n = w->next;
		ak_ready(w->cb, w->ctx);
		ak_free(w);
		w = n;
	}
}

void ak_future_resolve(ak_future *f, ak_val v) {
	if (f->state != AK_FUT_PENDING) {
		ak_release_val(v, (ak_kind)f->kind);
		return;
	}
	f->state = AK_FUT_DONE;
	f->result = v;
	settle(f);
}

void ak_future_reject(ak_future *f, void *err) {
	if (f->state != AK_FUT_PENDING) {
		ak_release(err);
		return;
	}
	f->state = AK_FUT_FAILED;
	f->error = err;
	settle(f);
}

void ak_future_wait(ak_future *f, ak_cb cb, void *ctx) {
	f->seen = true;
	if (f->state != AK_FUT_PENDING) {
		ak_ready(cb, ctx);
		return;
	}
	ak_waiter *w = ak_alloc(sizeof *w);
	w->cb = cb;
	w->ctx = ctx;
	w->next = f->waiters;
	f->waiters = w;
}

bool ak_future_unwait(ak_future *f, ak_cb cb, void *ctx) {
	for (ak_waiter **pp = &f->waiters; *pp; pp = &(*pp)->next) {
		ak_waiter *w = *pp;
		if (w->cb == cb && w->ctx == ctx) {
			*pp = w->next;
			ak_free(w);
			return true;
		}
	}
	return false;
}

void *ak_future_waiter(const ak_future *f, ak_cb cb) {
	for (const ak_waiter *w = f->waiters; w; w = w->next)
		if (w->cb == cb) return w->ctx;
	return NULL;
}

void ak_future_cancel(ak_future *f) {
	if (f->state != AK_FUT_PENDING) return;
	if (f->cancel) {
		// The work's to stop, and it settles f once it has: a task once
		// it's unwound through its defers, a native call once the
		// platform answers. So whoever waits for f waits for that.
		void (*c)(ak_future *) = f->cancel;
		f->cancel = NULL;
		c(f);
		return;
	}
	// The cancellation is made through the pending error's slot: one
	// already there (an error unwinding, whose frames' values are let go,
	// a stream's waiting next among them) stays.
	void *pending = ak_error_pending() ? ak_error_take() : NULL;
	ak_throw_cancel();
	void *err = ak_error_take();
	if (pending) ak_throw(pending);
	ak_future_reject(f, err);
}

ak_val ak_future_take(ak_future *f) {
	f->seen = true;
	if (f->state == AK_FUT_FAILED) {
		ak_throw(ak_retain(f->error));
		return (ak_val){0};
	}
	AK_ASSERT(f->state == AK_FUT_DONE);
	ak_retain_val(f->result, (ak_kind)f->kind);
	return f->result;
}

// ---- Sleep ----
//
// The timer holds no reference: dropping the future cancels its timer,
// so a sleep nobody awaits any more costs nothing.

static void sleep_fire(void *p) {
	ak_future *f = p;
	f->ctx = NULL;
	f->cancel = NULL;
	ak_future_resolve(f, (ak_val){0});
}

static void sleep_stop(void *ctx) {
	uint64_t id = (uint64_t)(uintptr_t)ctx;
	if (id) ak_timer_cancel(id);
}

static void sleep_cancel(ak_future *f) {
	sleep_stop(f->ctx);
	f->ctx = NULL;
	ak_throw_cancel();
	ak_future_reject(f, ak_error_take());
}

ak_future *ak_sleep(int64_t ns) {
	ak_future *f = ak_future_new(AK_K_VOID);
	f->cancel = sleep_cancel;
	f->drop_ctx = sleep_stop;
	f->ctx = (void *)(uintptr_t)ak_after(ns, sleep_fire, f);
	return f;
}
