// xo_posix.c gives DuckDB the memory calls that WASI does not have. Memory
// in the module is never paged out or mapped to a file, so each one has no
// work to do.
#include <stddef.h>
int madvise(void *addr, size_t len, int advice) { (void)addr; (void)len; (void)advice; return 0; }
int mlock(const void *addr, size_t len) { (void)addr; (void)len; return 0; }
int munlock(const void *addr, size_t len) { (void)addr; (void)len; return 0; }
int msync(void *addr, size_t len, int flags) { (void)addr; (void)len; (void)flags; return 0; }

// The module has one thread, so the destructor of a thread_local object runs
// when the program ends, like the destructor of a global.
int __cxa_atexit(void (*dtor)(void *), void *obj, void *dso);
int __cxa_thread_atexit(void (*dtor)(void *), void *obj, void *dso) { return __cxa_atexit(dtor, obj, dso); }
