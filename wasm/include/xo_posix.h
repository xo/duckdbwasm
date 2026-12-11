// xo_posix.h gives DuckDB the few POSIX names that WASI does not have. The
// module is one process with no terminal, no signals and no file locks, so
// each one reports that it cannot do the work.
#pragma once
#include <errno.h>
#include <fcntl.h>
#include <signal.h>
#include <sys/ioctl.h>
#include <sys/types.h>
#include <unistd.h>
#ifndef TIOCGWINSZ
#define TIOCGWINSZ 0x5413
struct winsize {
	unsigned short ws_row, ws_col, ws_xpixel, ws_ypixel;
};
#endif
#ifndef F_GETLK
#define F_GETLK 5
#define F_SETLK 6
#define F_SETLKW 7
#define F_RDLCK 0
#define F_WRLCK 1
#define F_UNLCK 2
#endif
#ifndef RLIMIT_NOFILE
#define RLIMIT_NOFILE 7
#define RLIM_INFINITY (~0ULL)
typedef unsigned long long rlim_t;
struct rlimit {
	rlim_t rlim_cur;
	rlim_t rlim_max;
};
static inline int getrlimit(int, struct rlimit *) { errno = ENOSYS; return -1; }
#endif
static inline int kill(pid_t, int) { errno = ENOSYS; return -1; }
static inline int sched_getcpu(void) { return -1; }
