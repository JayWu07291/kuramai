package screen

import "github.com/egoist/mygo/ui"

type lookups[K comparable, V any] struct {
	done    map[K]V
	reading map[K]bool
	ver     *ui.Signal[int]
}

func newLookups[K comparable, V any]() lookups[K, V] {
	return lookups[K, V]{ver: ui.NewSignal(0)}
}

func (l *lookups[K, V]) needs(k K) bool {
	if l.ver != nil {
		l.ver.Get()
	}
	_, ok := l.done[k]
	return !ok && !l.reading[k]
}

func (l *lookups[K, V]) want(k K) bool {
	if _, ok := l.done[k]; ok || l.reading[k] {
		return false
	}
	if l.reading == nil {
		l.reading = map[K]bool{}
	}
	l.reading[k] = true
	l.bump()
	return true
}

func (l *lookups[K, V]) got(k K, v V) {
	delete(l.reading, k)
	if l.done == nil {
		l.done = map[K]V{}
	}
	l.done[k] = v
	l.bump()
}

func (l *lookups[K, V]) forget(k K) {
	delete(l.done, k)
	l.bump()
}

func (l *lookups[K, V]) clear() {
	l.done, l.reading = nil, nil
	l.bump()
}

func (l *lookups[K, V]) bump() {
	if l.ver != nil {
		l.ver.Update(func(n int) int { return n + 1 })
	}
}

func (l *lookups[K, V]) get(k K) (V, bool) {
	if l.ver != nil {
		l.ver.Get()
	}
	v, ok := l.done[k]
	return v, ok
}
