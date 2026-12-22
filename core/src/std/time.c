// time.c: std/time's builtins, and platform/clock's. A Time
// (std/time/time.asuka) is an instant (nanoseconds since the Unix epoch),
// its zone, and the zone's offset at that instant, as Go's time.Time is:
// the wall clock's fields (year, month, day, …) are computed here when
// they're asked for. platform/clock's, the device's clock and zone:
//
//	clock.wallNanos() -> int           now; with the manual clock (tests),
//	                                   2026-01-01T00:00:00Z plus its time
//	clock.monotonic() -> Duration      (rt/lib.c's)
//	clock.offset(unix) -> int          the device's zone's offset from UTC
//	                                   at that second, in seconds east (UTC
//	                                   in tests, so they see the same dates,
//	                                   or fakeZone's)
//	clock.zoneName() -> string         the device's zone's IANA name, or ""
//	clock.fakeZone(name)               the zone a test's device is in; throws
//	                                   for a name it doesn't know, and
//	                                   outside a test
//
// std/time's, pure:
//
//	time.zoneID(name) -> string        a named zone's name as the database
//	                                   spells it; throws for one it lacks
//	time.zoneOffset(name, unix) -> int, time.zoneWallOffset(name, wall)
//	                                   likewise for a named zone (tz.c's;
//	                                   UTC's for a name it doesn't know)
//	time.zoneNames() -> [string]       the places' zones, and UTC
//	time.tzVersion() -> string         the database's release: 2026f
//	time.wallField(instant, offset, k) -> int   the wall clock's year (k
//	                                   0), month (1), day (2) or weekday
//	                                   (3: 0 Sunday to 6)
//	time.formatFields(pattern, instant, offset, zone) -> string
//	time.formatRFC3339(instant, offset) -> string   rfc3339()'s
//	time.parseRFC3339(s) -> int        the instant; throws
//	time.parsedOffset() -> int         the offset the last parse read, times
//	                                   2, plus 1 when a zone's name followed
//	time.parsedZone(s) -> string       the zone in its brackets, or ""
//	time.parseDurationNanos(s) -> int  a Go duration's nanoseconds; throws
#define _POSIX_C_SOURCE 200809L  // localtime_r under -std=c17
#include "std/std.h"
#include "std/tz.h"
#include "rt/sched.h"
#include "base/thread.h"

#include <stdio.h>
#include <time.h>

#define STR(i) ((ak_str *)args[i].p)

// The calendar by Neri and Schneider's Euclidean affine functions
// ("Euclidean affine functions and their application to calendar
// algorithms", 2022; Go's time package's since 1.23): a date from a day
// and back by multiplies and shifts of 32-bit numbers, no division, for
// days within NS_SPAN of 1970 (about ±32,800 years: every instant, and
// any wall clock but one made by hand with an offset of millennia,
// which takes Howard Hinnant's 64-bit algorithms below). Days count
// from an epoch NS_SHIFT 400-year eras before 0000-03-01, so every one
// in range is positive.
#define NS_SHIFT 82
#define NS_EPOCH (719468 + 146097 * NS_SHIFT)  // 1970-01-01's day from it
#define NS_SPAN 11000000

// ns_civil is days' date, days within NS_SPAN of 1970.
static void ns_civil(int64_t days, int64_t *y, int64_t *m, int64_t *d) {
	uint32_t n = (uint32_t)(days + NS_EPOCH);
	uint32_t n1 = 4 * n + 3;
	uint32_t c = n1 / 146097, nc = n1 % 146097 / 4;  // the century, the day in it
	uint32_t n2 = 4 * nc + 3;
	uint64_t p2 = (uint64_t)2939745 * n2;
	uint32_t z = (uint32_t)(p2 >> 32), ny = (uint32_t)p2 / 2939745 / 4;  // the year in the century, the day in it
	uint32_t n3 = 2141 * ny + 197913;
	uint32_t mo = n3 >> 16, da = (n3 & 65535) / 2141;  // from March
	uint32_t j = ny >= 306;  // January or February: the next year's
	*y = (int64_t)(100 * c + z + j) - 400 * NS_SHIFT;
	*m = j ? mo - 12 : mo;
	*d = da + 1;
}

// ns_days is y-m-d's day since 1970-01-01, y from -32,799 to 30,000 and
// m 1 to 12 (parse's: 0000 to 9999).
static int64_t ns_days(int64_t y, int64_t m, int64_t d) {
	uint32_t j = m <= 2;
	uint32_t yy = (uint32_t)(y + 400 * NS_SHIFT) - j, mm = j ? (uint32_t)m + 12 : (uint32_t)m;
	uint32_t c = yy / 100;
	uint32_t ys = 1461 * yy / 4 - c + c / 4, ms = (979 * mm - 2919) / 32;
	return (int64_t)ys + ms + d - 1 - NS_EPOCH;
}

// ---- The clock and the zone ----

static ak_val wall_nanos(ak_val *args, uint32_t n) {
	AK_UNUSED(args), AK_UNUSED(n);
	return (ak_val){.i = ak_sched_wall()};
}

// local_offset is the device's zone's offset at t, in seconds east (the
// base's: the platform's own, the browser's through its hook, UTC when
// asuka dev runs the app in UTC).
static int64_t local_offset(int64_t t) {
	if (ak_sched_manual()) {
		const char *z = ak_sched_test_zone();
		const ak_tz_name *nm = ak_tz_find(z, strlen(z));
		return nm ? ak_tz_offset(&ak_tz_zones[nm->zone], t).off : 0;
	}
	return ak_zone_offset(t, NULL);
}

static ak_val local_offset_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	return (ak_val){.i = local_offset(args[0].i)};
}

// ---- Named zones ----

static const ak_tz_zone *named(const ak_str *s) {
	const ak_tz_name *nm = ak_tz_find(s->data, s->len);
	return nm ? &ak_tz_zones[nm->zone] : NULL;
}

static int32_t named_at(const void *ctx, int64_t t) { return ak_tz_offset(ctx, t).off; }

static ak_val zone_id_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	const ak_tz_name *nm = ak_tz_find(STR(0)->data, STR(0)->len);
	if (!nm) {
		ak_throw_msg("time: no time zone is named %s in the tz database (%s): an IANA name, like America/New_York", STR(0)->data, ak_tz_version);
		return (ak_val){0};
	}
	return (ak_val){.p = ak_str_c(ak_tz_strs + nm->name)};
}

static ak_val zone_offset_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	const ak_tz_zone *z = named(STR(0));
	return (ak_val){.i = z ? ak_tz_offset(z, args[1].i).off : 0};
}

static ak_val zone_wall_offset_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	const ak_tz_zone *z = named(STR(0));
	return (ak_val){.i = z ? ak_tz_wall_offset(args[1].i, named_at, z) : 0};
}

static ak_val local_zone_name_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(args), AK_UNUSED(n);
	char buf[128];
	size_t len = ak_tz_local_name(buf, sizeof buf);
	return (ak_val){.p = ak_str_new(buf, len)};
}

static ak_val fake_zone_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	if (!ak_sched_manual()) {
		ak_throw_msg("clock.fake is for tests: an app's zone is its device's");
		return (ak_val){0};
	}
	const ak_tz_name *nm = ak_tz_find(STR(0)->data, STR(0)->len);
	if (!nm) return zone_id_fn(args, n);  // throws
	ak_sched_set_test_zone(ak_tz_strs + nm->name);
	return (ak_val){0};
}

static ak_val zone_names_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(args), AK_UNUSED(n);
	// The table is in lowercase's order; the list is in the names'.
	uint32_t count = 0;
	for (uint16_t i = 0; i < ak_tz_nnames; i++) count += ak_tz_names[i].listed;
	const char **names = ak_alloc(count * sizeof *names);
	uint32_t k = 0;
	for (uint16_t i = 0; i < ak_tz_nnames; i++)
		if (ak_tz_names[i].listed) names[k++] = ak_tz_strs + ak_tz_names[i].name;
	// An insertion sort: the order is nearly the names' already.
	for (uint32_t i = 1; i < count; i++) {
		const char *x = names[i];
		uint32_t j = i;
		for (; j > 0 && strcmp(names[j - 1], x) > 0; j--) names[j] = names[j - 1];
		names[j] = x;
	}
	ak_arr *a = ak_str_arr(count);
	for (uint32_t i = 0; i < count; i++) ak_str_arr_push(&a, names[i], strlen(names[i]));
	ak_free(names);
	return (ak_val){.p = a};
}

static ak_val tzdata_version_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(args), AK_UNUSED(n);
	return (ak_val){.p = ak_str_c(ak_tz_version)};
}

// ---- Formatting ----
//
// A subset of Unicode's date patterns (UTS #35), in English: letters are
// fields, repeated for width or form; text in '…' is literal, '' a quote;
// anything else is itself.

static const char *const month_names[] = {"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"};
static const char *const day_names[] = {"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"};

// A Time made by hand may have any offset: its fields are what that
// wall clock reads (wall_days wraps rather than overflows), and format
// as any.

// magnitude is |v|, INT64_MIN's too.
static uint64_t magnitude(int64_t v) { return v < 0 ? 0 - (uint64_t)v : (uint64_t)v; }

// wrap is v mod n, from 0 to n-1.
static int64_t wrap(int64_t v, int64_t n) {
	int64_t r = v % n;
	return r < 0 ? r + n : r;
}

// num writes v, zeros before it to width digits (a - before them).
static void num(ak_buf *b, int64_t v, int width) {
	if (v < 0) ak_buf_u8(b, '-');
	char d[24];
	int i = sizeof d;
	uint64_t u = magnitude(v);
	do {
		d[--i] = (char)('0' + u % 10);
		u /= 10;
	} while (u);
	for (int k = (int)sizeof d - i; k < width; k++) ak_buf_u8(b, '0');
	ak_buf_put(b, d + i, sizeof d - (size_t)i);
}

// day_of_year is y-m-d's day in its year (month 1 to 12).
static int64_t day_of_year(int64_t y, int64_t m, int64_t d) {
	static const int16_t before[12] = {0, 31, 59, 90, 120, 151, 181, 212, 243, 273, 304, 334};
	bool leap = y % 4 == 0 && (y % 100 != 0 || y % 400 == 0);
	uint64_t days = (uint64_t)(before[m - 1] + (m > 2 && leap));
	return (int64_t)(days + (uint64_t)d);  // a day past the year's wraps, never overflows
}

static void name(ak_buf *b, const char *s, int count) {
	size_t len = strlen(s);
	if (count == 3) len = 3;          // Jan, Mon
	else if (count == 5) len = 1;     // J, M
	else if (count == 6) len = 2;     // Mo (days)
	ak_buf_put(b, s, len);
}

static void zone(ak_buf *b, int64_t off, bool colon, bool minutes, bool z) {
	if (off == 0 && z) {
		ak_buf_u8(b, 'Z');
		return;
	}
	ak_buf_u8(b, off < 0 ? '-' : '+');
	uint64_t mag = magnitude(off);
	int64_t h = (int64_t)(mag / 3600), m = (int64_t)(mag / 60 % 60);
	num(b, h, 2);
	if (minutes || m) {
		if (colon) ak_buf_u8(b, ':');
		num(b, m, 2);
	}
}

typedef struct {
	int64_t year, month, day, hour, minute, second, nano, weekday, offset;
	const ak_str *zone;  // its IANA name, or ""
	int64_t unix;        // the instant, for its zone's abbreviation then
} fields;

// floor_div is a / b rounded down (b > 0); floor_mod what's left, 0 to
// b - 1.
static int64_t floor_div(int64_t a, int64_t b) { return a / b - (a % b < 0); }
static int64_t floor_mod(int64_t a, int64_t b) { return a % b + (a % b < 0 ? b : 0); }

// wall_days is the wall clock's day at instant (nanoseconds) on a zone
// offset seconds east (days since 1970-01-01), *secs its second in the
// day, *unix the instant's second. An offset made by hand wraps rather
// than overflows.
static int64_t wall_days(int64_t instant, int64_t offset, int64_t *secs, int64_t *unix) {
	*unix = floor_div(instant, 1000000000);
	int64_t wall = (int64_t)((uint64_t)*unix + (uint64_t)offset);
	*secs = floor_mod(wall, 86400);
	return floor_div(wall, 86400);
}

// civil is days' date (Neri and Schneider's within their span, else
// Howard Hinnant's civil_from_days).
static void civil(int64_t days, int64_t *y, int64_t *m, int64_t *d) {
	if (days > -NS_SPAN && days < NS_SPAN) {
		ns_civil(days, y, m, d);
		return;
	}
	int64_t z = days + 719468;
	int64_t era = floor_div(z, 146097);
	int64_t doe = z - era * 146097;
	int64_t yoe = (doe - doe / 1460 + doe / 36524 - doe / 146096) / 365;
	int64_t doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
	int64_t mp = (5 * doy + 2) / 153;
	*m = mp < 10 ? mp + 3 : mp - 9;
	*d = doy - (153 * mp + 2) / 5 + 1;
	*y = yoe + era * 400 + (*m <= 2);
}

// fields_at is the wall clock's fields at instant, offset seconds east.
static fields fields_at(int64_t instant, int64_t offset, const ak_str *zone_name) {
	fields f = {.offset = offset, .zone = zone_name};
	int64_t secs;
	int64_t days = wall_days(instant, offset, &secs, &f.unix);
	civil(days, &f.year, &f.month, &f.day);
	f.hour = secs / 3600;
	f.minute = secs / 60 % 60;
	f.second = secs % 60;
	f.nano = floor_mod(instant, 1000000000);
	f.weekday = wrap(days + 4, 7);
	return f;
}

// wall_field_fn(instant, offset, k): Time's year() (k 0), month() (1),
// day() (2), weekday() (3, 0 Sunday), hour() (4), minute() (5) and
// second() (6).
static ak_val wall_field_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	int64_t secs, unix, y, m, d, k = args[2].i;
	int64_t days = wall_days(args[0].i, args[1].i, &secs, &unix);
	switch (k) {
	case 3: return (ak_val){.i = wrap(days + 4, 7)};
	case 4: return (ak_val){.i = secs / 3600};
	case 5: return (ak_val){.i = secs / 60 % 60};
	case 6: return (ak_val){.i = secs % 60};
	}
	civil(days, &y, &m, &d);
	return (ak_val){.i = k == 0 ? y : k == 1 ? m : d};
}

// gmt is the localized GMT format: GMT, GMT+1, GMT+5:30 (short) or
// GMT+01:00 (long).
static void gmt(ak_buf *b, int64_t off, bool long_form) {
	ak_buf_put(b, "GMT", 3);
	if (off == 0) return;
	ak_buf_u8(b, off < 0 ? '-' : '+');
	uint64_t mag = magnitude(off);
	unsigned long long h = mag / 3600, m = mag / 60 % 60;
	if (long_form) ak_buf_printf(b, "%02llu:%02llu", h, m);
	else if (m) ak_buf_printf(b, "%llu:%02llu", h, m);
	else ak_buf_printf(b, "%llu", h);
}

// abbreviation is the time's zone's abbreviation then (EST, CET), when
// the database has one that's a name (not +03) at this offset.
static bool abbreviation(ak_buf *b, const fields *f) {
	if (!f->zone || !f->zone->len) return false;
	const ak_tz_name *nm = ak_tz_find(f->zone->data, f->zone->len);
	if (!nm) return false;
	ak_tz_at at = ak_tz_offset(&ak_tz_zones[nm->zone], f->unix);
	if (at.off != f->offset || !at.abbr_len || at.abbr[0] == '+' || at.abbr[0] == '-') return false;
	ak_buf_put(b, at.abbr, at.abbr_len);
	return true;
}

static void field(ak_buf *b, char c, int count, const fields *f) {
	switch (c) {
	case 'G':
		ak_buf_put(b, f->year > 0 ? "AD" : "BC", 2);
		break;
	case 'y':
	case 'u':
		if (count == 2) num(b, (f->year % 100 + 100) % 100, 2);
		else num(b, f->year, count);
		break;
	case 'M':
	case 'L':
		if (count <= 2) num(b, f->month, count);
		else name(b, month_names[wrap(wrap(f->month, 12) + 11, 12)], count);
		break;
	case 'd':
		num(b, f->day, count);
		break;
	case 'D':
		num(b, day_of_year(f->year, wrap(wrap(f->month, 12) + 11, 12) + 1, f->day), count);
		break;
	case 'E':
	case 'c':
	case 'e':
		if ((c == 'e' || c == 'c') && count <= 2) num(b, wrap(f->weekday, 7) + 1, count);
		else name(b, day_names[wrap(f->weekday, 7)], count < 3 ? 3 : count);
		break;
	case 'a':
		ak_buf_put(b, f->hour < 12 ? "AM" : "PM", 2);
		break;
	case 'h':
		num(b, f->hour % 12 == 0 ? 12 : f->hour % 12, count);
		break;
	case 'H':
		num(b, f->hour, count);
		break;
	case 'K':
		num(b, f->hour % 12, count);
		break;
	case 'k':
		num(b, f->hour == 0 ? 24 : f->hour, count);
		break;
	case 'm':
		num(b, f->minute, count);
		break;
	case 's':
		num(b, f->second, count);
		break;
	case 'S': {
		// Fractions of a second, truncated to count digits: the first 9
		// characters of printf's %09lld (a field made by hand may be
		// negative, or have more digits).
		char dg[24], d[32];
		int k = sizeof dg;
		uint64_t u = magnitude(f->nano);
		do {
			dg[--k] = (char)('0' + u % 10);
			u /= 10;
		} while (u);
		int nd = (int)sizeof dg - k, at = 0;
		if (f->nano < 0) d[at++] = '-';
		for (int z = nd + at; z < 9; z++) d[at++] = '0';
		memcpy(d + at, dg + k, (size_t)nd);
		for (int i = 0; i < count; i++) ak_buf_u8(b, i < 9 ? (uint8_t)d[i] : '0');
		break;
	}
	case 'Z':
		if (count == 4) {
			ak_buf_put(b, "GMT", 3);
			if (f->offset) zone(b, f->offset, true, true, false);
		} else {
			zone(b, f->offset, count == 5, true, count == 5);
		}
		break;
	case 'X':
	case 'x':
		zone(b, f->offset, count >= 3, count >= 2, c == 'X');
		break;
	case 'z':
		if (count >= 4 || !abbreviation(b, f)) gmt(b, f->offset, count >= 4);
		break;
	case 'O':
		gmt(b, f->offset, count >= 4);
		break;
	case 'V':
		if (!f->zone || !f->zone->len) {
			zone(b, f->offset, true, true, true);
		} else if (count == 3) {
			// The exemplar city: the name's last part, its _ spaces.
			const char *city = strrchr(f->zone->data, '/');
			city = city ? city + 1 : f->zone->data;
			for (; *city; city++) ak_buf_u8(b, *city == '_' ? ' ' : (uint8_t)*city);
		} else {
			ak_buf_put(b, f->zone->data, f->zone->len);
		}
		break;
	default:
		for (int i = 0; i < count; i++) ak_buf_u8(b, (uint8_t)c);
	}
}

static ak_str *format(const ak_str *p, const fields *f) {
	ak_buf b = {0};
	for (uint32_t i = 0; i < p->len;) {
		char c = p->data[i];
		if (c == '\'') {
			if (i + 1 < p->len && p->data[i + 1] == '\'') {
				ak_buf_u8(&b, '\'');
				i += 2;
				continue;
			}
			// Quoted text, '' inside it a quote.
			i++;
			while (i < p->len) {
				if (p->data[i] == '\'') {
					if (i + 1 < p->len && p->data[i + 1] == '\'') {
						ak_buf_u8(&b, '\'');
						i += 2;
						continue;
					}
					i++;
					break;
				}
				ak_buf_u8(&b, (uint8_t)p->data[i++]);
			}
			continue;
		}
		if ((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
			int count = 0;
			while (i < p->len && p->data[i] == c) i++, count++;
			field(&b, c, count, f);
			continue;
		}
		ak_buf_u8(&b, (uint8_t)c);
		i++;
	}
	ak_str *s = ak_str_new((const char *)b.data, b.len);
	ak_buf_free(&b);
	return s;
}

// format_fields(pattern, instant, offset, zone): Time.format().
static ak_val format_fields(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	fields f = fields_at(args[1].i, args[2].i, STR(3));
	return (ak_val){.p = format(STR(0), &f)};
}

// format_rfc3339_fn(instant, offset): Time.rfc3339(), written straight:
// 2026-03-07T15:04:05Z, .123456789 when the nanoseconds aren't 0,
// +01:00 when the offset isn't. What the fast form doesn't fit (a year
// before 0 or past 9999, an offset of 100 hours, made by hand) goes
// through format() and its pattern.
static ak_val format_rfc3339_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	int64_t instant = args[0].i, off = args[1].i, secs, unix, y, mo, d;
	civil(wall_days(instant, off, &secs, &unix), &y, &mo, &d);
	uint32_t sd = (uint32_t)secs;  // 0 to 86399: unsigned divisions are shorter
	int64_t h = sd / 3600, mi = sd / 60 % 60, sec = sd % 60, ns = floor_mod(instant, 1000000000);
	bool plain = y >= 0 && y <= 9999 && off > -360000 && off < 360000;
	if (!plain) {
		fields f = fields_at(instant, off, NULL);
		ak_str *pat = ak_str_c(ns == 0 ? "yyyy-MM-dd'T'HH:mm:ssXXX" : "yyyy-MM-dd'T'HH:mm:ss.SSSSSSSSSXXX");
		ak_str *s = format(pat, &f);
		ak_release(pat);
		return (ak_val){.p = s};
	}
	// Two digits at a time, from a table (Go's and the C libraries' way).
	static const char pairs[201] =
	    "00010203040506070809101112131415161718192021222324252627282930313233343536373839"
	    "40414243444546474849505152535455565758596061626364656667686970717273747576777879"
	    "8081828384858687888990919293949596979899";
	char b[40];
	size_t k = 0;
#define D2(v) (memcpy(b + k, pairs + 2 * (v), 2), k += 2)
	D2(y / 100), D2(y % 100);
	b[k++] = '-', D2(mo), b[k++] = '-', D2(d), b[k++] = 'T';
	D2(h), b[k++] = ':', D2(mi), b[k++] = ':', D2(sec);
	if (ns) {
		b[k++] = '.';
		uint32_t u = (uint32_t)ns;  // 0 to 999,999,999
		b[k + 8] = (char)('0' + u % 10), u /= 10;
		for (int i = 6; i >= 0; i -= 2, u /= 100) memcpy(b + k + i, pairs + 2 * (u % 100), 2);
		k += 9;
	}
	if (off == 0) {
		b[k++] = 'Z';
	} else {
		uint64_t mag = magnitude(off);
		int64_t oh = (int64_t)(mag / 3600), om = (int64_t)(mag / 60 % 60);
		b[k++] = off < 0 ? '-' : '+';
		D2(oh), b[k++] = ':', D2(om);
	}
#undef D2
	return (ak_val){.p = ak_str_new(b, k)};
}

// ---- RFC 3339 ----

static bool digits(const char *s, size_t len, size_t *i, int n, int64_t *out) {
	int64_t v = 0;
	for (int k = 0; k < n; k++) {
		if (*i >= len || s[*i] < '0' || s[*i] > '9') return false;
		v = v * 10 + (s[(*i)++] - '0');
	}
	*out = v;
	return true;
}

static bool leap(int64_t y) { return (y % 4 == 0 && y % 100 != 0) || y % 400 == 0; }

static int64_t month_days(int64_t y, int64_t m) {
	static const int8_t d[] = {31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31};
	return m == 2 && leap(y) ? 29 : d[m - 1];
}

// d2 reads two digits at s (false: they aren't).
static inline bool d2(const char *s, int64_t *out) {
	unsigned a = (unsigned)(s[0] - '0'), b = (unsigned)(s[1] - '0');
	*out = (int64_t)(a * 10 + b);
	return a < 10 && b < 10;
}

// parse_rfc3339 reads 2006-01-02T15:04:05.999999999Z07:00 (a t or a space
// for the T, z for Z, the fraction optional), from 1678 to 2261, at the
// start of s: *end is where it ends, s's end or an annotation's [.
static bool parse_rfc3339(const char *s, size_t len, int64_t *instant, int64_t *offset, size_t *end) {
	size_t i = 19;
	int64_t y, y2, mo, d, h, mi, sec, nano = 0, off = 0;
	// Its date and time are always 19 bytes, read in place.
	if (len < 20 || !d2(s, &y) || !d2(s + 2, &y2) || s[4] != '-' || !d2(s + 5, &mo) || s[7] != '-' || !d2(s + 8, &d)) return false;
	y = y * 100 + y2;
	if ((s[10] != 'T' && s[10] != 't' && s[10] != ' ') || !d2(s + 11, &h) || s[13] != ':' || !d2(s + 14, &mi) || s[16] != ':' || !d2(s + 17, &sec)) return false;
	if (i < len && s[i] == '.') {
		i++;
		int k = 0;
		int64_t scale = 100000000;
		while (i < len && s[i] >= '0' && s[i] <= '9') {
			nano += (s[i++] - '0') * scale;
			scale /= 10;
			k++;
		}
		if (k == 0) return false;
	}
	if (i >= len) return false;
	if (s[i] == 'Z' || s[i] == 'z') {
		i++;
	} else if (s[i] == '+' || s[i] == '-') {
		int sign = s[i++] == '-' ? -1 : 1;
		int64_t oh, om;
		if (!digits(s, len, &i, 2, &oh) || i >= len || s[i++] != ':' || !digits(s, len, &i, 2, &om)) return false;
		if (oh > 23 || om > 59) return false;
		off = sign * (oh * 3600 + om * 60);
	} else {
		return false;
	}
	if (i != len && s[i] != '[') return false;
	*end = i;
	if (mo < 1 || mo > 12 || d < 1 || d > month_days(y, mo) || h > 23 || mi > 59 || sec > 59) return false;
	int64_t secs = ns_days(y, mo, d) * 86400 + h * 3600 + mi * 60 + sec - off;
	// An instant is an int of nanoseconds: 1677 to 2262.
	if (__builtin_mul_overflow(secs, 1000000000, instant) || __builtin_add_overflow(*instant, nano, instant)) return false;
	*offset = off;
	return true;
}

// parse_offset reads an annotation's offset, +01:00, as seconds east.
static bool parse_offset(const char *s, size_t len, int64_t *off) {
	size_t i = 1;
	int64_t h, m;
	if (len != 6 || (s[0] != '+' && s[0] != '-') || !digits(s, len, &i, 2, &h) || s[i++] != ':' || !digits(s, len, &i, 2, &m)) return false;
	if (h > 23 || m > 59) return false;
	*off = (s[0] == '-' ? -1 : 1) * (h * 3600 + m * 60);
	return true;
}

// What the last parse on this thread read besides the instant, for
// parsedOffset and parsedZone, which std/time asks right after it (a
// Time in three calls, not an array made and freed for it).
// One thread-local, so one lookup of it (a call on Apple's systems).
static AK_TLS struct {
	int64_t offset;
	size_t zone_at, zone_end;
} parsed;

// parse_fn reads RFC 3339's time and RFC 9557's annotations after it:
// a time zone first ([Europe/Paris], [!Europe/Paris], [+01:00]), which
// must agree with the offset, then [key=value]s, ignored unless critical
// ([!u-ca=…]). Its answer: the instant; the offset, and where the zone's
// name is in s (start and end bytes; equal without one), kept for
// parsedOffset and parsedZone.
static ak_val parse_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	const ak_str *str = STR(0);
	const char *s = str->data;
	size_t len = str->len;
	size_t base;
	int64_t instant, offset, zs = 0, ze = 0;
	if (!parse_rfc3339(s, len, &instant, &offset, &base)) {
		ak_throw_msg("time: %s isn't an RFC 3339 time from 1678 to 2261 (2006-01-02T15:04:05Z)", s);
		return (ak_val){0};
	}
	for (size_t i = base, k = 0; i < len; k++) {
		const char *close = s[i] == '[' ? memchr(s + i, ']', len - i) : NULL;
		if (!close) {
			ak_throw_msg("time: %s has text after its time that isn't an annotation ([Europe/Paris])", s);
			return (ak_val){0};
		}
		size_t a = i + 1, e = (size_t)(close - s);
		bool critical = a < e && s[a] == '!';
		a += critical;
		if (memchr(s + a, '=', e - a)) {
			if (critical) {
				ak_throw_msg("time: %s has a critical annotation it doesn't know ([!%.*s])", s, (int)(e - a), s + a);
				return (ak_val){0};
			}
		} else if (k > 0 || a == e) {
			ak_throw_msg("time: %s has a time zone annotation that isn't its first", s);
			return (ak_val){0};
		} else if (s[a] == '+' || s[a] == '-') {
			int64_t off;
			if (!parse_offset(s + a, e - a, &off) || off != offset) {
				ak_throw_msg("time: %s's annotation %.*s isn't its offset", s, (int)(e - a), s + a);
				return (ak_val){0};
			}
		} else {
			const ak_tz_name *nm = ak_tz_find(s + a, e - a);
			if (!nm) {
				ak_throw_msg("time: %s names a time zone the tz database (%s) doesn't have: %.*s", s, ak_tz_version, (int)(e - a), s + a);
				return (ak_val){0};
			}
			int64_t secs = instant / 1000000000 - (instant % 1000000000 < 0);
			int32_t want = ak_tz_offset(&ak_tz_zones[nm->zone], secs).off;
			if (want != offset) {
				ak_buf b = {0};
				zone(&b, want, true, true, false);
				ak_buf_u8(&b, 0);
				ak_throw_msg("time: %s's offset isn't %.*s's then (%s)", s, (int)(e - a), s + a, (const char *)b.data);
				ak_buf_free(&b);
				return (ak_val){0};
			}
			zs = (int64_t)a, ze = (int64_t)e;
		}
		i = e + 1;
	}
	// Offsets are whole minutes: the low bit says whether a zone's name
	// followed, so a time without one is two calls (parsedZone's only
	// for one with it).
	parsed.offset = offset * 2 + (ze > zs);
	parsed.zone_at = (size_t)zs, parsed.zone_end = (size_t)ze;
	return (ak_val){.i = instant};
}

static ak_val parsed_offset_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(args), AK_UNUSED(n);
	return (ak_val){.i = parsed.offset};
}

// parsed_zone_fn(s): the zone's name in s, the string the last parse
// read; "" without one.
static ak_val parsed_zone_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	const ak_str *s = STR(0);
	size_t at = parsed.zone_at, end = parsed.zone_end;
	if (end <= at || end > s->len) return (ak_val){.p = ak_str_empty()};
	return (ak_val){.p = ak_str_new(s->data + at, end - at)};
}

// ---- Durations ----

// leading_fraction reads a fraction's digits: as many as an int holds,
// and its scale (10 to their count); those past them are only skipped.
static uint64_t leading_fraction(const char *s, size_t len, size_t *i, double *scale) {
	uint64_t x = 0;
	bool overflow = false;
	*scale = 1;
	for (; *i < len && s[*i] >= '0' && s[*i] <= '9'; (*i)++) {
		if (overflow) continue;
		if (x > (UINT64_C(1) << 63) / 10) {
			overflow = true;
			continue;
		}
		uint64_t y = x * 10 + (uint64_t)(s[*i] - '0');
		if (y > UINT64_C(1) << 63) {
			overflow = true;
			continue;
		}
		x = y;
		*scale *= 10;
	}
	return x;
}

// unit_ns is a duration's unit's nanoseconds: Go's, and min (Asuka's
// literals': 2min); 0 for none.
static uint64_t unit_ns(const char *u, size_t n) {
	static const struct {
		const char *name;
		uint64_t ns;
	} units[] = {
		{"ns", 1}, {"us", 1000}, {"\xc2\xb5s", 1000}, {"\xce\xbcs", 1000}, {"ms", 1000000},
		{"s", 1000000000}, {"m", 60000000000}, {"min", 60000000000}, {"h", 3600000000000},
	};
	for (size_t k = 0; k < sizeof units / sizeof units[0]; k++)
		if (strlen(units[k].name) == n && memcmp(units[k].name, u, n) == 0) return units[k].ns;
	return 0;
}

// parse_duration reads Go's durations (time.ParseDuration): a sign, then
// numbers with units: 1h30m, 2.5s, -1m30s, 250ms; 0 alone needs none.
// why says what's wrong when it can't.
static bool parse_duration(const char *s, size_t len, int64_t *out, const char **why, const char **unit, size_t *unit_len) {
	size_t i = 0;
	bool neg = false;
	*why = NULL;
	if (i < len && (s[i] == '-' || s[i] == '+')) neg = s[i++] == '-';
	if (len - i == 1 && s[i] == '0') {
		*out = 0;
		return true;
	}
	if (i == len) return false;
	const uint64_t limit = UINT64_C(1) << 63;
	uint64_t d = 0;
	while (i < len) {
		if (!(s[i] == '.' || (s[i] >= '0' && s[i] <= '9'))) return false;
		size_t start = i;
		uint64_t v = 0;
		for (; i < len && s[i] >= '0' && s[i] <= '9'; i++) {
			if (v > limit / 10) goto overflow;
			v = v * 10 + (uint64_t)(s[i] - '0');
			if (v > limit) goto overflow;
		}
		bool pre = i != start, post = false;
		uint64_t f = 0;
		double scale = 1;
		if (i < len && s[i] == '.') {
			i++;
			size_t fs = i;
			f = leading_fraction(s, len, &i, &scale);
			post = i != fs;
		}
		if (!pre && !post) return false;
		size_t u = i;
		while (i < len && s[i] != '.' && !(s[i] >= '0' && s[i] <= '9')) i++;
		if (u == i) {
			*why = "it has no unit (1h, 30m, 2.5s, 250ms)";
			return false;
		}
		uint64_t ns = unit_ns(s + u, i - u);
		if (!ns) {
			*why = "unit";
			*unit = s + u, *unit_len = i - u;
			return false;
		}
		if (v > limit / ns) goto overflow;
		v *= ns;
		if (f > 0) {
			v += (uint64_t)((double)f * ((double)ns / scale));
			if (v > limit) goto overflow;
		}
		d += v;
		if (d > limit) goto overflow;
	}
	if (!neg && d > limit - 1) goto overflow;
	*out = neg ? (int64_t)(0 - d) : (int64_t)d;
	return true;
overflow:
	*why = "it's longer than a Duration holds (about 292 years)";
	return false;
}

static ak_val parse_duration_fn(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	const char *why, *unit = NULL;
	size_t unit_len = 0;
	int64_t d;
	if (!parse_duration(STR(0)->data, STR(0)->len, &d, &why, &unit, &unit_len)) {
		if (why && unit) ak_throw_msg("time: %s isn't a duration: its unit %.*s isn't one of h, m (or min), s, ms, us (or \xc2\xb5s) and ns", STR(0)->data, (int)unit_len, unit);
		else if (why) ak_throw_msg("time: %s isn't a duration: %s", STR(0)->data, why);
		else ak_throw_msg("time: %s isn't a duration (1h30m, 250ms, 2.5s, -1m)", STR(0)->data);
		return (ak_val){0};
	}
	return (ak_val){.i = d};
}

// platform/clock's: the device's clock and its zone (a table of its own:
// std/time is pure, and an app that only formats dates links none of it).
const ak_lib_entry ak_std_clock[] = {
	{"clock.wallNanos", wall_nanos},
	{"clock.offset", local_offset_fn},
	{"clock.zoneName", local_zone_name_fn},
	{"clock.fakeZone", fake_zone_fn},
	{NULL, NULL},
};

const ak_lib_entry ak_std_time[] = {
	{"time.wallField", wall_field_fn},
	{"time.formatFields", format_fields},
	{"time.formatRFC3339", format_rfc3339_fn},
	{"time.parseRFC3339", parse_fn},
	{"time.parsedOffset", parsed_offset_fn},
	{"time.parsedZone", parsed_zone_fn},
	{"time.zoneID", zone_id_fn},
	{"time.zoneOffset", zone_offset_fn},
	{"time.zoneWallOffset", zone_wall_offset_fn},
	{"time.zoneNames", zone_names_fn},
	{"time.tzVersion", tzdata_version_fn},
	{"time.parseDurationNanos", parse_duration_fn},
	{NULL, NULL},
};
