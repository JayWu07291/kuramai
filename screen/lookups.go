package screen

type lookups[K comparable, V any] struct {
	done    map[K]V
	reading map[K]bool
}

func (l *lookups[K, V]) want(k K) bool {
	if _, ok := l.done[k]; ok || l.reading[k] {
		return false
	}
	if l.reading == nil {
		l.reading = map[K]bool{}
	}
	l.reading[k] = true
	return true
}

func (l *lookups[K, V]) got(k K, v V) {
	delete(l.reading, k)
	if l.done == nil {
		l.done = map[K]V{}
	}
	l.done[k] = v
}

func (l *lookups[K, V]) forget(k K) { delete(l.done, k) }

func (l *lookups[K, V]) get(k K) (V, bool) {
	v, ok := l.done[k]
	return v, ok
}
