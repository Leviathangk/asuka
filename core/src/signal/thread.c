// thread.c: the main-thread check, over pthreads or Win32.
#if !defined(_WIN32) && !defined(_POSIX_C_SOURCE)
#define _POSIX_C_SOURCE 200809L
#endif
#include "signal/signal_impl.h"

#if defined(_WIN32)
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
static uintptr_t self(void) { return (uintptr_t)GetCurrentThreadId(); }
#elif defined(__wasm__) && !defined(_REENTRANT)
static uintptr_t self(void) { return 1; } // one thread
#else
#include <pthread.h>
// pthread_t is a scalar on every platform the core targets.
static uintptr_t self(void) { return (uintptr_t)pthread_self(); }
#endif

#define g ak_sig

void ak_signal_bind_thread(void) {
	ak_graph *m = ak_signal_main_graph();
	m->main_thread = self();
	m->thread_bound = true;
}

void ak_signal_bind_graph_thread(ak_graph *n) {
	n->main_thread = self();
	n->thread_bound = true;
}

bool ak_signal_on_main_thread(void) {
	const ak_graph *m = ak_signal_main_graph();
	return !m->thread_bound || self() == m->main_thread;
}

// ak_sig_check_thread reports whether the caller may write; in debug
// builds, a write off the graph's thread (the main thread's, or a
// server's loop's for its own) panics.
bool ak_sig_check_thread(void) {
#if defined(AK_DEBUG) || defined(AK_TEST)
	if (AK_UNLIKELY(g->thread_bound && self() != g->main_thread)) {
		ak_sig_panic(NULL, "signal: write off the main thread; use asuka_post");
		return false;
	}
#endif
	return true;
}
