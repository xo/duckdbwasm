// xo_threads.h gives a libc++ that was built without threads the types of
// <mutex>, <shared_mutex>, <condition_variable> and <thread> that DuckDB
// names. The module runs on one thread, so a lock does nothing, and a wait
// that nothing can end aborts.
#pragma once
#include <__config>
#if !_LIBCPP_HAS_THREADS
#include <stddef.h>
#include <stdlib.h>
#include <__chrono/duration.h>
#include <__chrono/time_point.h>
#include <__functional/hash.h>
#include <__memory/shared_ptr.h>
#include <__atomic/memory_order.h>
#include <__mutex/tag_types.h>
#include <__mutex/lock_guard.h>
#include <__mutex/unique_lock.h>
_LIBCPP_BEGIN_NAMESPACE_STD
struct mutex {
	constexpr mutex() noexcept = default;
	mutex(const mutex &) = delete;
	mutex &operator=(const mutex &) = delete;
	void lock() {}
	bool try_lock() { return true; }
	void unlock() {}
};
struct recursive_mutex : mutex {};
struct timed_mutex : mutex {
	template <class D> bool try_lock_for(const D &) { return true; }
	template <class T> bool try_lock_until(const T &) { return true; }
};
struct recursive_timed_mutex : timed_mutex {};
struct shared_mutex : mutex {
	void lock_shared() {}
	bool try_lock_shared() { return true; }
	void unlock_shared() {}
};
struct shared_timed_mutex : shared_mutex {};
template <class M>
class shared_lock {
public:
	using mutex_type = M;
	shared_lock() noexcept = default;
	explicit shared_lock(M &m) : m_(&m), owns_(true) { m.lock_shared(); }
	shared_lock(M &m, defer_lock_t) noexcept : m_(&m) {}
	shared_lock(M &m, try_to_lock_t) : m_(&m), owns_(m.try_lock_shared()) {}
	shared_lock(M &m, adopt_lock_t) : m_(&m), owns_(true) {}
	~shared_lock() { if (owns_) m_->unlock_shared(); }
	shared_lock(shared_lock &&o) noexcept : m_(o.m_), owns_(o.owns_) { o.m_ = nullptr; o.owns_ = false; }
	shared_lock &operator=(shared_lock &&o) noexcept {
		if (owns_) m_->unlock_shared();
		m_ = o.m_; owns_ = o.owns_; o.m_ = nullptr; o.owns_ = false;
		return *this;
	}
	void lock() { m_->lock_shared(); owns_ = true; }
	bool try_lock() { return owns_ = m_->try_lock_shared(); }
	void unlock() { m_->unlock_shared(); owns_ = false; }
	M *release() noexcept { M *m = m_; m_ = nullptr; owns_ = false; return m; }
	bool owns_lock() const noexcept { return owns_; }
	explicit operator bool() const noexcept { return owns_; }
	M *mutex() const noexcept { return m_; }
private:
	M *m_ = nullptr;
	bool owns_ = false;
};
template <class L1, class L2, class... L>
void lock(L1 &l1, L2 &l2, L &...l) { l1.lock(); l2.lock(); (l.lock(), ...); }
template <class L1, class L2, class... L>
int try_lock(L1 &l1, L2 &l2, L &...l) { l1.lock(); l2.lock(); (l.lock(), ...); return -1; }
template <class T> bool atomic_is_lock_free(const shared_ptr<T> *) { return false; }
template <class T> shared_ptr<T> atomic_load(const shared_ptr<T> *p) { return *p; }
template <class T> shared_ptr<T> atomic_load_explicit(const shared_ptr<T> *p, memory_order) { return *p; }
template <class T> void atomic_store(shared_ptr<T> *p, shared_ptr<T> r) { p->swap(r); }
template <class T> void atomic_store_explicit(shared_ptr<T> *p, shared_ptr<T> r, memory_order) { p->swap(r); }
template <class T> shared_ptr<T> atomic_exchange(shared_ptr<T> *p, shared_ptr<T> r) { p->swap(r); return r; }
enum class cv_status { no_timeout, timeout };
struct condition_variable {
	void notify_one() noexcept {}
	void notify_all() noexcept {}
	template <class L> void wait(L &) { abort(); }
	template <class L, class P> void wait(L &, P p) { if (!p()) abort(); }
	template <class L, class D> cv_status wait_for(L &, const D &) { return cv_status::timeout; }
	template <class L, class D, class P> bool wait_for(L &, const D &, P p) { return p(); }
	template <class L, class T> cv_status wait_until(L &, const T &) { return cv_status::timeout; }
	template <class L, class T, class P> bool wait_until(L &, const T &, P p) { return p(); }
};
using condition_variable_any = condition_variable;
class thread {
public:
	class id {
	public:
		friend bool operator==(id, id) noexcept { return true; }
		friend bool operator!=(id, id) noexcept { return false; }
		friend bool operator<(id, id) noexcept { return false; }
	};
	thread() noexcept = default;
	template <class F, class... A> explicit thread(F &&, A &&...) { abort(); }
	bool joinable() const noexcept { return false; }
	void join() {}
	void detach() {}
	id get_id() const noexcept { return id(); }
	static unsigned hardware_concurrency() noexcept { return 1; }
};
template <> struct hash<thread::id> {
	size_t operator()(thread::id) const noexcept { return 0; }
};
namespace this_thread {
inline thread::id get_id() noexcept { return thread::id(); }
inline void yield() noexcept {}
template <class R, class P> void sleep_for(const chrono::duration<R, P> &) {}
template <class C, class D> void sleep_until(const chrono::time_point<C, D> &) {}
} // namespace this_thread
_LIBCPP_END_NAMESPACE_STD
#endif
