// Over-the-air updates at launch (core/src/abi/ota.c): which update runs
// in place of the build's code, and which is set aside. A build with no
// fingerprint takes none; an update of another build's fingerprint is
// left as it is; one whose module doesn't load, or whose last two
// launches ended early (their launching marks left behind), is set aside,
// its files renamed .bad.
#define _POSIX_C_SOURCE 200809L
#if defined(__APPLE__)
#define _DARWIN_C_SOURCE
#elif defined(__linux__)
#define _GNU_SOURCE
#endif
#include "t.h"
#include "abi/ota.h"
#include "std/std.h"

#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#if defined(__APPLE__)
#include <TargetConditionals.h>
#endif

static char updates[1100];

TEST(ota_read_to_eof) {
	char bytes[5000];
	memset(bytes, 'a', sizeof bytes);
	bytes[1] = 0;  // the module reader must preserve embedded zeroes
	const size_t sizes[] = {0, 3, 4096, sizeof bytes};
	for (size_t i = 0; i < sizeof sizes / sizeof sizes[0]; i++) {
		size_t size = sizes[i], len = 1;
		FILE *f = tmpfile();
		REQUIRE(f);
		CHECK_EQ_INT(fwrite(bytes, 1, size, f), size);
		rewind(f);
		char *buf = ak_ota_test_read_stream(f, &len);
		fclose(f);
		REQUIRE(buf);
		CHECK_EQ_INT(len, size);
		if (len == size) {
			CHECK(memcmp(buf, bytes, size) == 0);
			CHECK(buf[size] == 0);
		}
		free(buf);
	}
}

#if (defined(__APPLE__) && TARGET_OS_OSX) || (defined(__linux__) && !defined(__ANDROID__))
#if defined(__APPLE__)
static int partial_read(void *ctx, char *buf, int size) {
#else
static ssize_t partial_read(void *ctx, char *buf, size_t size) {
#endif
	size_t *sent = ctx;
	if (*sent == 3) {
		errno = EIO;
		return -1;
	}
	size_t n = 3 - *sent;
	if (n > (size_t)size) n = (size_t)size;
	memcpy(buf, &"abc"[*sent], n);
	*sent += n;
	return n;
}

TEST(ota_discards_partial_read_on_error) {
	size_t sent = 0, len = 42;
#if defined(__APPLE__)
	FILE *f = funopen(&sent, partial_read, NULL, NULL, NULL);
#else
	FILE *f = fopencookie(&sent, "r", (cookie_io_functions_t){.read = partial_read});
#endif
	REQUIRE(f);
	char *buf = ak_ota_test_read_stream(f, &len);
	CHECK(ferror(f));
	fclose(f);
	CHECK_EQ_INT(sent, 3);
	CHECK(buf == NULL);
	CHECK_EQ_INT(len, 42);
	free(buf);
}
#endif

static void put(const char *name, const char *text) {
	char p[1200];
	snprintf(p, sizeof p, "%s/%s", updates, name);
	FILE *f = fopen(p, "wb");
	fputs(text, f);
	fclose(f);
}

static bool there(const char *name) {
	char p[1200];
	struct stat st;
	snprintf(p, sizeof p, "%s/%s", updates, name);
	return stat(p, &st) == 0;
}

static void fresh_dir(void) {
	char *app = ak_fs_temp_dir();
	ak_fs_set_app_dir(app);
	snprintf(updates, sizeof updates, "%s/Updates", app);
	mkdir(updates, 0755);
	free(app);
}

TEST(ota_none_or_not_this_builds) {
	fresh_dir();
	CHECK(ak_ota_take_for("abc") == NULL);  // none in place
	put("current", "1.0.0+1\nother\n1.0.0+1.asukab\n");
	put("1.0.0+1.asukab", "not a module");
	CHECK(ak_ota_take_for("") == NULL);     // a build without updates
	CHECK(ak_ota_take_for("abc") == NULL);  // another build's: left alone
	CHECK(there("current") && there("1.0.0+1.asukab") && !there("launching"));
}

TEST(ota_set_aside_when_it_doesnt_load) {
	fresh_dir();
	put("current", "1.0.0+2\nabc\n1.0.0+2.asukab\n");
	put("1.0.0+2.asukab", "not a module");
	CHECK(ak_ota_take_for("abc") == NULL);
	CHECK(!there("current") && !there("1.0.0+2.asukab") && !there("launching"));
	CHECK(there("1.0.0+2.asukab.bad") && there("1.0.0+2.asukab.current.bad"));
}

TEST(ota_set_aside_after_a_launch_that_ended_early) {
	fresh_dir();
	put("current", "1.0.0+3\nabc\n1.0.0+3.asukab\n");
	put("1.0.0+3.asukab", "not a module");
	// One launch that ended early: the module is tried again (it doesn't
	// load here, so it's set aside for that instead; the mark says one).
	put("launching", "1.0.0+3\n1\n");
	CHECK(ak_ota_take_for("abc") == NULL);
	CHECK(!there("current") && !there("launching") && there("1.0.0+3.asukab.bad"));
	// A file name that leaves the directory isn't read.
	put("current", "1.0.0+4\nabc\n../x\n");
	CHECK(ak_ota_take_for("abc") == NULL);
	CHECK(there("current"));
}

T_MAIN()
