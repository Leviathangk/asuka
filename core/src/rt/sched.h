// sched.h: futures, a loop's queues and timers: what async code (the
// VM's tasks, compiled C, native calls) waits on and resumes from.
//
// A loop (ak_loop) is a thread's: the main thread's, which every app and
// program has, and a server's with workers (rfcs/0020), each on a thread
// of its own. What follows works on the current loop: the thread's own,
// or, on a thread that runs no loop (spawn's workers, a server's I/O
// thread), the main thread's.
//
// Three queues run on a loop's thread:
//   - ready: callbacks to run soon, in order (a future's waiters, tasks
//     to resume). ak_sched_run drains it; the UI runtime calls it after
//     each event and posted callback, before it flushes.
//   - posted: callbacks other threads ask for (ak_post, thread-safe).
//     The host is asked to call ak_sched_run_posted soon (ak_sched_set_wake).
//   - timers: callbacks after a delay (ak_after), from a timer thread
//     that posts them, or a host's own timers (ak_sched_set_timer).
#ifndef AK_SCHED_H
#define AK_SCHED_H

#include "rt/rt.h"

typedef void (*ak_cb)(void *ctx);

typedef struct ak_loop ak_loop;

// ak_loop_current is the thread's loop: its own, or the main thread's.
ak_loop *ak_loop_current(void);
ak_loop *ak_loop_main(void);
bool ak_loop_is_main(const ak_loop *l);
// ak_loop_new makes a loop for a thread to run (ak_loop_enter); freed,
// once nothing posts to it, by ak_loop_free.
ak_loop *ak_loop_new(void);
void ak_loop_free(ak_loop *l);
// ak_loop_enter makes l the calling thread's loop, and gives the one it
// had (NULL: back to the main's).
ak_loop *ak_loop_enter(ak_loop *l);
// ak_loop_post queues cb to run on l's thread. Any thread.
void ak_loop_post(ak_loop *l, ak_cb cb, void *ctx);
// ak_loop_set_wake sets what asks l's thread to run what's posted to it
// (ak_sched_run_posted, there). Any thread may call wake.
void ak_loop_set_wake(ak_loop *l, void (*wake)(void *ctx), void *ctx);
void ak_loop_wake(ak_loop *l);
bool ak_loop_has_posted(ak_loop *l);
// Work on other threads that will post to l holds it (ak_sched_hold,
// for the current loop's): a loop's thread ends only once nothing does.
void ak_loop_hold(ak_loop *l);
void ak_loop_unhold(ak_loop *l);
bool ak_loop_held(ak_loop *l);
// A loop other than the main's runs its own timers: its thread waits
// at most until ak_loop_next_timer's time, then ak_loop_run_timers.
bool ak_loop_next_timer(ak_loop *l, int64_t *at);
bool ak_loop_has_timers(ak_loop *l);
void ak_loop_run_timers(ak_loop *l);
// A loop's slots: a module's state that's each loop's own (platform/net's
// sockets, a server's), made as the loop first needs it and let go with
// the loop (ak_loop_free calls drop). The main loop's modules keep theirs
// in their own statics.
enum { AK_LOOP_NET, AK_LOOP_COMMAND, AK_LOOP_HTTP, AK_LOOP_CYCLES, AK_LOOP_NSLOTS };
void *ak_loop_slot(ak_loop *l, int key);
void ak_loop_set_slot(ak_loop *l, int key, void *p, void (*drop)(void *p));
// ak_loop_cancel_trim drops the loop's timer that gives memory back (a
// loop that's ending, which would otherwise wait for it).
void ak_loop_cancel_trim(ak_loop *l);

// ak_ready queues cb to run on the loop's thread at its next ak_sched_run.
void ak_ready(ak_cb cb, void *ctx);
// ak_sched_run runs ready callbacks until none is left; false when there
// was nothing to run.
bool ak_sched_run(void);
bool ak_sched_has_ready(void);

// ak_post queues cb to run on the current loop's thread: the main
// thread's, from a thread that runs no loop. Any thread.
void ak_post(ak_cb cb, void *ctx);
void ak_sched_run_posted(void);
// Work on other threads that will post back (spawn's jobs, native calls)
// holds the scheduler; a test's loop waits for it (ak_sched_wait_posted)
// rather than deciding that nothing is left to run.
void ak_sched_hold(void);
void ak_sched_unhold(void);
bool ak_sched_held(void);
// ak_sched_wait_posted blocks until something is posted or nothing holds
// the scheduler. Tests only: the main thread never blocks otherwise.
void ak_sched_wait_posted(void);
// ak_sched_set_wake sets what asks the host to call ak_sched_run_posted
// (the host's post callback). Any thread may call wake.
void ak_sched_set_wake(void (*wake)(void));
// ak_sched_wake asks the host to call ak_sched_run_posted soon: work made
// ready after the last ak_sched_run of an event (a task a flush disposed,
// resumed to unwind) runs then, not at the next event.
void ak_sched_wake(void);

// ak_after runs cb on the loop's thread after ns nanoseconds; the result
// cancels it with ak_timer_cancel (a no-op once it ran).
uint64_t ak_after(int64_t ns, ak_cb cb, void *ctx);
void ak_timer_cancel(uint64_t id);
// ak_sched_set_timer replaces the timer thread with the host's timers
// (the web's setTimeout): schedule(id, ns) must call ak_timer_fire(id)
// on the main thread after ns.
void ak_sched_set_timer(void (*schedule)(uint64_t id, int64_t ns), void (*cancel)(uint64_t id));
void ak_timer_fire(uint64_t id);

// Tests drive time: with a manual clock, ak_after's timers fire only when
// ak_sched_advance moves the clock past them.
void ak_sched_manual_clock(bool on);
void ak_sched_advance(int64_t ns);
// ak_sched_begin_test starts the next test's time: the wall clock at
// AK_TEST_EPOCH again and the device in UTC. ak_sched_now goes on, so a
// timer the last test left keeps its place.
void ak_sched_begin_test(void);
// ak_sched_next_timer gives when the next timer is due (false: none).
bool ak_sched_next_timer(int64_t *at);
int64_t ak_sched_now(void);
// ak_sched_manual reports the manual clock (a test's run). Any thread.
bool ak_sched_manual(void);
// The zone the device is in as the manual clock runs: UTC, until a test
// sets another (platform/clock's fake), and again for the next
// (ak_sched_begin_test). name is static: the tz database's. Set on the main
// thread, read on any.
void ak_sched_set_test_zone(const char *name);
const char *ak_sched_test_zone(void);
// ak_sched_wall is the time since the Unix epoch in nanoseconds: the
// system's, or with the manual clock AK_TEST_EPOCH plus the test's
// time, so tests see the same dates on every run. Any thread.
int64_t ak_sched_wall(void);
#define AK_TEST_EPOCH INT64_C(1767225600000000000)  // 2026-01-01T00:00:00Z

// ---- Futures ----

typedef enum { AK_FUT_PENDING, AK_FUT_DONE, AK_FUT_FAILED } ak_fut_state;

typedef struct ak_waiter ak_waiter;

typedef struct ak_future {
	ak_opaque h;  // tag AK_TAG_TASK
	uint8_t state;
	uint8_t kind;  // the result's kind
	ak_val result;
	void *error;
	ak_waiter *waiters;
	// cancel is called once when the future is cancelled while pending
	// (its owner went away, a race was won): it stops the work (a timer, a
	// native call, a task), and the future is settled once the work has
	// stopped (a task, once it's unwound through its defers). Without
	// one, cancelling rejects the future at once.
	void (*cancel)(struct ak_future *f);
	void *ctx;
	void (*drop_ctx)(void *ctx);
	// held: references the work itself holds until it settles (a native
	// call's table), not a waiter's: a task cancelled while it waits
	// cancels the future when nobody else holds it.
	uint8_t held;
	// seen: whether anything has looked for its outcome (waited for it,
	// or taken it). A failed future dropped unseen gives its error to
	// unseen(unseen_ctx, err), as JavaScript reports a rejection nobody
	// handled; dropped otherwise, unseen(unseen_ctx, NULL) lets ctx go.
	bool seen;
	void (*unseen)(void *ctx, void *err);
	void *unseen_ctx;
} ak_future;

ak_future *ak_future_new(ak_kind k);
void ak_future_resolve(ak_future *f, ak_val v);  // takes v; main thread
void ak_future_reject(ak_future *f, void *err);   // takes err
// ak_future_wait calls cb(ctx) from the ready queue once f is no longer
// pending (at once, queued, if it isn't now).
void ak_future_wait(ak_future *f, ak_cb cb, void *ctx);
// ak_future_unwait removes a waiter ak_future_wait added (a no-op once
// it was queued).
bool ak_future_unwait(ak_future *f, ak_cb cb, void *ctx);  // whether it was waiting
// ak_future_waiter is the ctx of f's first waiter that waits with cb
// (NULL: none): the debugger's, finding the task awaiting a task.
void *ak_future_waiter(const ak_future *f, ak_cb cb);
void ak_future_cancel(ak_future *f);
// ak_future_take gives the result (owned, retained) or throws the error.
ak_val ak_future_take(ak_future *f);

// ak_sleep is a future resolved after ns.
ak_future *ak_sleep(int64_t ns);

#endif
