package seqring

// Versions follows a list whose items change in place (the active
// connections: their byte counters move every second) and answers which
// items were added, changed or removed since a cursor.
type Versions[T any] struct {
	id    func(T) string
	equal func(a, b T) bool

	seq     uint64
	floor   uint64 // removals at or before floor are forgotten: older cursors get the whole list
	entries map[string]verEntry[T]
	gone    []removal
}

type verEntry[T any] struct {
	val     T
	ver     uint64
	seenSeq uint64
}

type removal struct {
	id  string
	seq uint64
}

// keepRemovals is how many updates removals are remembered for; a client
// that has not read for longer gets the whole list.
const keepRemovals = 600

// NewVersions follows items by id, comparing them with equal.
func NewVersions[T any](id func(T) string, equal func(a, b T) bool) *Versions[T] {
	return &Versions[T]{id: id, equal: equal, entries: map[string]verEntry[T]{}}
}

// Update records the current list. Not safe for concurrent use.
func (v *Versions[T]) Update(items []T) {
	v.seq++
	cur := v.seq
	for _, it := range items {
		id := v.id(it)
		if old, ok := v.entries[id]; ok {
			if !v.equal(old.val, it) {
				old.val = it
				old.ver = cur
			}
			old.seenSeq = cur
			v.entries[id] = old
		} else {
			v.entries[id] = verEntry[T]{val: it, ver: cur, seenSeq: cur}
		}
	}
	for id, e := range v.entries {
		if e.seenSeq != cur {
			delete(v.entries, id)
			v.gone = append(v.gone, removal{id, cur})
		}
	}
	drop := 0
	for drop < len(v.gone) && cur-v.gone[drop].seq > keepRemovals {
		v.floor = v.gone[drop].seq
		v.gone[drop] = removal{}
		drop++
	}
	if drop > 0 {
		if drop == len(v.gone) {
			if cap(v.gone) > 256 {
				v.gone = nil
			} else {
				v.gone = v.gone[:0]
			}
		} else {
			n := copy(v.gone, v.gone[drop:])
			clear(v.gone[n:])
			v.gone = v.gone[:n]
		}
	}
}

// Seq is the cursor of the current list.
func (v *Versions[T]) Seq() uint64 { return v.seq }

// Delta is the answer of Since.
type Delta[T any] struct {
	Cursor  uint64
	Full    bool     // Changed is the whole list: replace the copy held
	Changed []T      // new or changed items, in list order
	Removed []string // ids of items gone since
}

// Since returns what changed in items (the list last passed to Update)
// after since; since 0 returns the whole list.
func (v *Versions[T]) Since(items []T, since uint64) Delta[T] {
	d := Delta[T]{Cursor: v.seq}
	if since == 0 || since < v.floor || since > v.seq {
		d.Full = true
		d.Changed = append([]T(nil), items...)
		return d
	}
	for _, it := range items {
		if v.entries[v.id(it)].ver > since {
			d.Changed = append(d.Changed, it)
		}
	}
	for _, g := range v.gone {
		if g.seq > since {
			d.Removed = append(d.Removed, g.id)
		}
	}
	return d
}
