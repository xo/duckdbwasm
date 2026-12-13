// xo_sqlite.c gives the SQLite of the extension sqlite_scanner its operating
// system layer. build.sh compiles that SQLite with SQLITE_OS_OTHER, because
// its unix layer does not build for WASI (D14). The extension opens every
// file through its own VFS, which reads the file system of DuckDB, and asks
// the default VFS only for the time, a sleep and random bytes. So the default
// VFS here opens no file.

#include <stdlib.h>
#include <string.h>
#include <time.h>

#include "sqlite3.h"

static int xo_open(sqlite3_vfs *vfs, const char *name, sqlite3_file *f, int flags, int *out) {
	(void)vfs, (void)name, (void)flags, (void)out;
	f->pMethods = 0;
	return SQLITE_CANTOPEN;
}

static int xo_delete(sqlite3_vfs *vfs, const char *name, int sync) {
	(void)vfs, (void)name, (void)sync;
	return SQLITE_IOERR_DELETE;
}

static int xo_access(sqlite3_vfs *vfs, const char *name, int flags, int *out) {
	(void)vfs, (void)name, (void)flags;
	*out = 0;
	return SQLITE_OK;
}

static int xo_full_pathname(sqlite3_vfs *vfs, const char *name, int n, char *out) {
	(void)vfs;
	sqlite3_snprintf(n, out, "%s", name);
	return SQLITE_OK;
}

static int xo_randomness(sqlite3_vfs *vfs, int n, char *out) {
	(void)vfs;
	arc4random_buf(out, (size_t)n);
	return n;
}

// xo_sleep does not sleep. The module runs on one thread, so no other
// connection can release a lock while it waits.
static int xo_sleep(sqlite3_vfs *vfs, int micros) {
	(void)vfs;
	return micros;
}

static int xo_current_time(sqlite3_vfs *vfs, double *out) {
	(void)vfs;
	struct timespec ts;
	clock_gettime(CLOCK_REALTIME, &ts);
	*out = 2440587.5 + ((double)ts.tv_sec + ts.tv_nsec / 1e9) / 86400.0;
	return SQLITE_OK;
}

static int xo_last_error(sqlite3_vfs *vfs, int n, char *out) {
	(void)vfs, (void)n, (void)out;
	return 0;
}

static sqlite3_vfs xo_vfs = {
	1, sizeof(sqlite3_file), 512, 0, "xo", 0,
	xo_open, xo_delete, xo_access, xo_full_pathname,
	0, 0, 0, 0,
	xo_randomness, xo_sleep, xo_current_time, xo_last_error,
};

int sqlite3_os_init(void) { return sqlite3_vfs_register(&xo_vfs, 1); }

int sqlite3_os_end(void) { return SQLITE_OK; }
