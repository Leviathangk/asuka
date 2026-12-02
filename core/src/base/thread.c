#define _POSIX_C_SOURCE 200809L  // clock_gettime under -std=c17
#include "base/thread.h"

void (*ak_thread_end)(void);

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

const char *ak_strerror(int e, char *buf, size_t cap) {
	if (!cap) return "";
#if defined(_WIN32)
	if (strerror_s(buf, cap, e) != 0) snprintf(buf, cap, "error %d", e);
#elif defined(__wasm__)
	snprintf(buf, cap, "%s", strerror(e));  // one thread
#else
	// POSIX's strerror_r (this file asks for _POSIX_C_SOURCE, not GNU's).
	if (strerror_r(e, buf, cap) != 0) snprintf(buf, cap, "error %d", e);
#endif
	return buf;
}

#if defined(_WIN32)

void ak_mutex_lock(ak_mutex *m) { AcquireSRWLockExclusive(m); }
void ak_mutex_unlock(ak_mutex *m) { ReleaseSRWLockExclusive(m); }
void ak_cond_init(ak_cond *c) { InitializeConditionVariable(c); }
void ak_mutex_init(ak_mutex *m) { InitializeSRWLock(m); }
void ak_mutex_destroy(ak_mutex *m) { AK_UNUSED(m); }
void ak_cond_destroy(ak_cond *c) { AK_UNUSED(c); }
void ak_cond_wait(ak_cond *c, ak_mutex *m) { SleepConditionVariableSRW(c, m, INFINITE, 0); }
bool ak_cond_wait_ns(ak_cond *c, ak_mutex *m, int64_t ns) {
	// Milliseconds, rounded up; more than a DWORD counts is INFINITE (a
	// wait that long is a wait for the signal).
	int64_t ms = ns <= 0 ? 0 : ns / 1000000 + (ns % 1000000 != 0);
	return SleepConditionVariableSRW(c, m, ms >= INFINITE ? INFINITE : (DWORD)ms, 0) != 0;
}
void ak_cond_signal(ak_cond *c) { WakeConditionVariable(c); }
void ak_cond_broadcast(ak_cond *c) { WakeAllConditionVariable(c); }

typedef struct { void (*fn)(void *); void *arg; } start_t;
static DWORD WINAPI trampoline(LPVOID p) {
	start_t s = *(start_t *)p;
	ak_free(p);
	s.fn(s.arg);
	if (ak_thread_end) ak_thread_end();
	return 0;
}
bool ak_thread_start(void (*fn)(void *), void *arg) {
	start_t *s = ak_alloc(sizeof *s);
	s->fn = fn;
	s->arg = arg;
	HANDLE h = CreateThread(NULL, 0, trampoline, s, 0, NULL);
	if (!h) {
		ak_free(s);
		return false;
	}
	CloseHandle(h);
	return true;
}
int64_t ak_now_ns(void) {
	static LARGE_INTEGER freq;
	if (!freq.QuadPart) QueryPerformanceFrequency(&freq);
	LARGE_INTEGER c;
	QueryPerformanceCounter(&c);
	return (int64_t)((double)c.QuadPart * 1e9 / (double)freq.QuadPart);
}
int64_t ak_wall_ns(void) {
	FILETIME ft;
	GetSystemTimePreciseAsFileTime(&ft);
	uint64_t t = ((uint64_t)ft.dwHighDateTime << 32 | ft.dwLowDateTime) - 116444736000000000ull;
	return (int64_t)t * 100;
}
uint64_t ak_thread_id(void) { return GetCurrentThreadId(); }

#elif defined(__wasm__)

void ak_mutex_lock(ak_mutex *m) { AK_UNUSED(m); }
void ak_mutex_unlock(ak_mutex *m) { AK_UNUSED(m); }
void ak_cond_init(ak_cond *c) { AK_UNUSED(c); }
void ak_mutex_init(ak_mutex *m) { *m = 0; }
void ak_mutex_destroy(ak_mutex *m) { AK_UNUSED(m); }
void ak_cond_destroy(ak_cond *c) { AK_UNUSED(c); }
void ak_cond_wait(ak_cond *c, ak_mutex *m) { AK_UNUSED(c); AK_UNUSED(m); }
bool ak_cond_wait_ns(ak_cond *c, ak_mutex *m, int64_t ns) { AK_UNUSED(c); AK_UNUSED(m); AK_UNUSED(ns); return false; }
void ak_cond_signal(ak_cond *c) { AK_UNUSED(c); }
void ak_cond_broadcast(ak_cond *c) { AK_UNUSED(c); }
bool ak_thread_start(void (*fn)(void *), void *arg) { AK_UNUSED(fn); AK_UNUSED(arg); return false; }
int64_t ak_now_ns(void) {
	struct timespec ts;
	clock_gettime(CLOCK_MONOTONIC, &ts);
	return (int64_t)ts.tv_sec * 1000000000 + ts.tv_nsec;
}
int64_t ak_wall_ns(void) {
	struct timespec ts;
	clock_gettime(CLOCK_REALTIME, &ts);
	return (int64_t)ts.tv_sec * 1000000000 + ts.tv_nsec;
}
uint64_t ak_thread_id(void) { return 1; }

#else

void ak_mutex_lock(ak_mutex *m) { pthread_mutex_lock(m); }
void ak_mutex_unlock(ak_mutex *m) { pthread_mutex_unlock(m); }
void ak_cond_init(ak_cond *c) { pthread_cond_init(c, NULL); }
void ak_mutex_init(ak_mutex *m) { pthread_mutex_init(m, NULL); }
void ak_mutex_destroy(ak_mutex *m) { pthread_mutex_destroy(m); }
void ak_cond_destroy(ak_cond *c) { pthread_cond_destroy(c); }
void ak_cond_wait(ak_cond *c, ak_mutex *m) { pthread_cond_wait(c, m); }
bool ak_cond_wait_ns(ak_cond *c, ak_mutex *m, int64_t ns) {
	if (ns < 0) ns = 0;
	struct timespec ts;
	clock_gettime(CLOCK_REALTIME, &ts);
	// The deadline in seconds and nanoseconds, as far as a time_t
	// reaches: a wait past it is a wait for the signal.
	int64_t sec = ns / 1000000000;
	long nsec = ts.tv_nsec + (long)(ns % 1000000000);
	if (nsec >= 1000000000) sec++, nsec -= 1000000000;
	const int64_t max = sizeof(time_t) >= 8 ? INT64_MAX : INT32_MAX;
	ts.tv_sec = (int64_t)ts.tv_sec > max - sec ? (time_t)max : (time_t)((int64_t)ts.tv_sec + sec);
	ts.tv_nsec = nsec;
	return pthread_cond_timedwait(c, m, &ts) == 0;
}
void ak_cond_signal(ak_cond *c) { pthread_cond_signal(c); }
void ak_cond_broadcast(ak_cond *c) { pthread_cond_broadcast(c); }

typedef struct { void (*fn)(void *); void *arg; } start_t;
static void *trampoline(void *p) {
	start_t s = *(start_t *)p;
	ak_free(p);
	s.fn(s.arg);
	if (ak_thread_end) ak_thread_end();
	return NULL;
}
bool ak_thread_start(void (*fn)(void *), void *arg) {
	start_t *s = ak_alloc(sizeof *s);
	s->fn = fn;
	s->arg = arg;
	pthread_t t;
	if (pthread_create(&t, NULL, trampoline, s) != 0) {
		ak_free(s);
		return false;
	}
	pthread_detach(t);
	return true;
}
int64_t ak_now_ns(void) {
	struct timespec ts;
	clock_gettime(CLOCK_MONOTONIC, &ts);
	return (int64_t)ts.tv_sec * 1000000000 + ts.tv_nsec;
}
int64_t ak_wall_ns(void) {
	struct timespec ts;
	clock_gettime(CLOCK_REALTIME, &ts);
	return (int64_t)ts.tv_sec * 1000000000 + ts.tv_nsec;
}
uint64_t ak_thread_id(void) { return (uint64_t)(uintptr_t)pthread_self(); }

#endif

// ---- The time zone ----

int32_t (*ak_zone_offset_hook)(int64_t t);
static bool zone_utc;

void ak_zone_set_utc(bool on) { zone_utc = on; }

#if !defined(__wasm__)
// days_from_civil is the days since 1970-01-01 of a proleptic Gregorian
// date (Howard Hinnant's algorithm).
static inline int64_t days_from_civil(int64_t y, int m, int d) {
	y -= m <= 2;
	int64_t era = (y >= 0 ? y : y - 399) / 400;
	int64_t yoe = y - era * 400;
	int64_t doy = (153 * (m + (m > 2 ? -3 : 9)) + 2) / 5 + d - 1;
	int64_t doe = yoe * 365 + yoe / 4 - yoe / 100 + doy;
	return era * 146097 + doe - 719468;
}
#endif

int32_t ak_zone_offset(int64_t t, bool *utc) {
	if (utc) *utc = false;
	if (zone_utc) {
		if (utc) *utc = true;
		return 0;
	}
	if (ak_zone_offset_hook) return ak_zone_offset_hook(t);
#if defined(__wasm__)
	if (utc) *utc = true;
	return 0;
#else
#if defined(_WIN32)
	uint64_t ft = (uint64_t)(t + 11644473600LL) * 10000000ull;
	FILETIME f = {(DWORD)ft, (DWORD)(ft >> 32)};
	SYSTEMTIME st, lt;
	if (!FileTimeToSystemTime(&f, &st) || !SystemTimeToTzSpecificLocalTime(NULL, &st, &lt)) return 0;
	int64_t local = days_from_civil(lt.wYear, lt.wMonth, lt.wDay) * 86400 + lt.wHour * 3600 + lt.wMinute * 60 + lt.wSecond;
#else
	time_t tt = (time_t)t;
	struct tm tm;
	if (!localtime_r(&tt, &tm)) return 0;
	int64_t local = days_from_civil((int64_t)tm.tm_year + 1900, tm.tm_mon + 1, tm.tm_mday) * 86400 + tm.tm_hour * 3600 + tm.tm_min * 60 + tm.tm_sec;
#endif
	int32_t off = (int32_t)(local - t);
	if (off == 0 && utc) {
		const char *tz = getenv("TZ");
		*utc = tz && (strncmp(tz, "UTC", 3) == 0 || strncmp(tz, "Etc/UTC", 7) == 0 || strcmp(tz, "Universal") == 0);
	}
	return off;
#endif
}
