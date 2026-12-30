// Package queue is the in-memory playback queue: an ordered list of items with
// a current index that is always valid (0 when empty).
package queue

import "math/rand"

// Source is where an item comes from: a local file served by the media server,
// or a URL the receiver fetches directly.
type Source struct {
	Path  string // local file (served by internal/media)
	URL   string // remote/direct URL
	MIME  string
	Title string // optional override for URL-derived titles
}

// IsURL reports whether the source is a URL rather than a local file.
func (s Source) IsURL() bool { return s.URL != "" }

// Item is one queue entry.
type Item struct {
	ID     string
	Title  string
	Source Source
}

// Queue is a slice plus a current index. The zero value is an empty queue.
type Queue struct {
	items []Item
	index int
}

// New builds a queue from items, with index 0.
func New(items ...Item) *Queue {
	q := &Queue{}
	q.Replace(items...)
	return q
}

// Replace swaps the whole queue (index 0). Used when a browser Enter or a URL
// turns the queue into a single item.
func (q *Queue) Replace(items ...Item) {
	q.items = append([]Item(nil), items...)
	q.index = 0
	q.clampIndex()
}

// Len is the number of items.
func (q *Queue) Len() int { return len(q.items) }

// Index is the current index (0 when empty).
func (q *Queue) Index() int { return q.index }

// Items returns a copy of the items.
func (q *Queue) Items() []Item {
	out := make([]Item, len(q.items))
	copy(out, q.items)
	return out
}

// At returns the item at i.
func (q *Queue) At(i int) (Item, bool) {
	if i < 0 || i >= len(q.items) {
		return Item{}, false
	}
	return q.items[i], true
}

// Current returns the item at the index.
func (q *Queue) Current() (Item, bool) { return q.At(q.index) }

// Add appends an item and returns its index.
func (q *Queue) Add(it Item) int {
	q.items = append(q.items, it)
	return len(q.items) - 1
}

// Insert places an item at i (clamped to 0..len). When i <= current index the
// index shifts so the current item stays current. Returns the final position.
func (q *Queue) Insert(i int, it Item) int {
	if i < 0 {
		i = 0
	}
	if i > len(q.items) {
		i = len(q.items)
	}
	q.items = append(q.items, Item{})
	copy(q.items[i+1:], q.items[i:])
	q.items[i] = it
	if i <= q.index && len(q.items) > 1 {
		q.index++
	}
	q.clampIndex()
	return i
}

// Remove deletes index i. Removing the current item keeps the index in place,
// so the next item becomes current (clamped at the end). Returns the removed
// item.
func (q *Queue) Remove(i int) (Item, bool) {
	if i < 0 || i >= len(q.items) {
		return Item{}, false
	}
	removed := q.items[i]
	q.items = append(q.items[:i], q.items[i+1:]...)
	if i < q.index {
		q.index--
	}
	q.clampIndex()
	return removed, true
}

// Move relocates the item at from to its final index to. The current item
// remains current unless it is the item being moved.
func (q *Queue) Move(from, to int) bool {
	if from < 0 || from >= len(q.items) || to < 0 || to >= len(q.items) {
		return false
	}
	if from == to {
		return true
	}

	item := q.items[from]
	copy(q.items[from:], q.items[from+1:])
	q.items = q.items[:len(q.items)-1]
	q.items = append(q.items, Item{})
	copy(q.items[to+1:], q.items[to:len(q.items)-1])
	q.items[to] = item

	switch {
	case from == q.index:
		q.index = to
	case from < q.index && to >= q.index:
		q.index--
	case from > q.index && to <= q.index:
		q.index++
	}
	return true
}

// ShuffleUpcoming randomizes only items after the current item.
func (q *Queue) ShuffleUpcoming(rng *rand.Rand) bool {
	if rng == nil || len(q.items)-q.index < 3 {
		return false
	}
	start := q.index + 1
	rng.Shuffle(len(q.items)-start, func(i, j int) {
		q.items[start+i], q.items[start+j] = q.items[start+j], q.items[start+i]
	})
	return true
}

// Clear removes every item and resets the current index.
func (q *Queue) Clear() {
	q.items = nil
	q.index = 0
}

// KeepCurrent removes pending items while retaining the current queue item.
// It returns the number of removed pending items.
func (q *Queue) KeepCurrent() int {
	if len(q.items) == 0 {
		return 0
	}
	current := q.items[q.index]
	removed := len(q.items) - 1
	q.items = []Item{current}
	q.index = 0
	return removed
}

// Set replaces the item at i.
func (q *Queue) Set(i int, it Item) bool {
	if i < 0 || i >= len(q.items) {
		return false
	}
	q.items[i] = it
	return true
}

// SetIndex moves the cursor if i is valid.
func (q *Queue) SetIndex(i int) bool {
	if i < 0 || i >= len(q.items) {
		return false
	}
	q.index = i
	return true
}

// Next advances one position. It does not wrap: at the last item it returns
// false and the index stays put.
func (q *Queue) Next() (Item, bool) {
	if q.index+1 >= len(q.items) {
		return Item{}, false
	}
	q.index++
	return q.items[q.index], true
}

// Prev goes back one position, without wrapping at the first item.
func (q *Queue) Prev() (Item, bool) {
	if q.index-1 < 0 {
		return Item{}, false
	}
	q.index--
	return q.items[q.index], true
}

func (q *Queue) clampIndex() {
	switch {
	case len(q.items) == 0:
		q.index = 0
	case q.index < 0:
		q.index = 0
	case q.index >= len(q.items):
		q.index = len(q.items) - 1
	}
}
