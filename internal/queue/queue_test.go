package queue

import (
	"fmt"
	"testing"
)

func item(id string) Item {
	return Item{ID: id, Title: id, Source: Source{Path: "/media/" + id + ".mp4", MIME: "video/mp4"}}
}

func ids(q *Queue) []string {
	var out []string
	for _, it := range q.Items() {
		out = append(out, it.ID)
	}
	return out
}

func TestNewAndCurrent(t *testing.T) {
	q := New(item("a"), item("b"), item("c"))
	if q.Len() != 3 || q.Index() != 0 {
		t.Fatalf("len=%d index=%d", q.Len(), q.Index())
	}
	cur, ok := q.Current()
	if !ok || cur.ID != "a" {
		t.Fatalf("current = %+v ok=%v", cur, ok)
	}
}

func TestEmptyQueueInvariants(t *testing.T) {
	var q Queue
	if q.Len() != 0 || q.Index() != 0 {
		t.Fatalf("zero value: len=%d index=%d", q.Len(), q.Index())
	}
	if _, ok := q.Current(); ok {
		t.Fatal("empty queue has a current item")
	}
	if _, ok := q.Next(); ok {
		t.Fatal("Next on empty queue")
	}
	if _, ok := q.Prev(); ok {
		t.Fatal("Prev on empty queue")
	}
	if q.SetIndex(3) {
		t.Fatal("SetIndex accepted an invalid index")
	}
}

func TestNextPrevNoWrap(t *testing.T) {
	q := New(item("a"), item("b"))
	if it, ok := q.Next(); !ok || it.ID != "b" || q.Index() != 1 {
		t.Fatalf("next = %+v ok=%v index=%d", it, ok, q.Index())
	}
	if _, ok := q.Next(); ok || q.Index() != 1 {
		t.Fatalf("next at last: ok=%v index=%d", ok, q.Index())
	}
	if it, ok := q.Prev(); !ok || it.ID != "a" || q.Index() != 0 {
		t.Fatalf("prev = %+v ok=%v index=%d", it, ok, q.Index())
	}
	if _, ok := q.Prev(); ok || q.Index() != 0 {
		t.Fatalf("prev at first: ok=%v index=%d", ok, q.Index())
	}
}

func TestAddInsertSet(t *testing.T) {
	q := New(item("a"), item("b"))
	if i := q.Add(item("c")); i != 2 {
		t.Fatalf("Add index = %d", i)
	}
	// Inserting before the current item keeps it current.
	q.SetIndex(1) // b
	if i := q.Insert(0, item("z")); i != 0 {
		t.Fatalf("Insert index = %d", i)
	}
	if got := ids(q); fmt.Sprint(got) != "[z a b c]" {
		t.Fatalf("items = %v", got)
	}
	if cur, _ := q.Current(); cur.ID != "b" {
		t.Fatalf("current = %q, want b (index %d)", cur.ID, q.Index())
	}
	// Inserting after the current item does not move it.
	q.Insert(4, item("y"))
	if cur, _ := q.Current(); cur.ID != "b" {
		t.Fatalf("current = %q after tail insert", cur.ID)
	}
	// Clamped insert.
	q.Insert(99, item("tail"))
	if last, _ := q.At(q.Len() - 1); last.ID != "tail" {
		t.Fatalf("last = %q", last.ID)
	}
	if !q.Set(0, item("zz")) {
		t.Fatal("Set failed")
	}
	if first, _ := q.At(0); first.ID != "zz" {
		t.Fatalf("first = %q", first.ID)
	}
	if q.Set(99, item("no")) {
		t.Fatal("Set accepted an invalid index")
	}
}

func TestInsertIntoEmpty(t *testing.T) {
	var q Queue
	q.Insert(0, item("a"))
	if cur, ok := q.Current(); !ok || cur.ID != "a" || q.Index() != 0 {
		t.Fatalf("current = %+v ok=%v index=%d", cur, ok, q.Index())
	}
}

func TestRemoveAdjustsIndex(t *testing.T) {
	q := New(item("a"), item("b"), item("c"))
	q.SetIndex(1) // b

	// Remove before current: index follows the same item.
	if _, ok := q.Remove(0); !ok {
		t.Fatal("Remove failed")
	}
	if cur, _ := q.Current(); cur.ID != "b" || q.Index() != 0 {
		t.Fatalf("current = %q index=%d, want b/0", cur.ID, q.Index())
	}

	// Remove the current: the next item takes its place.
	if removed, ok := q.Remove(0); !ok || removed.ID != "b" {
		t.Fatalf("removed = %+v ok=%v", removed, ok)
	}
	if cur, _ := q.Current(); cur.ID != "c" || q.Index() != 0 {
		t.Fatalf("current = %q index=%d, want c/0", cur.ID, q.Index())
	}

	// Remove the last remaining item: index returns to 0.
	q.Remove(0)
	if q.Len() != 0 || q.Index() != 0 {
		t.Fatalf("len=%d index=%d", q.Len(), q.Index())
	}
	if _, ok := q.Remove(0); ok {
		t.Fatal("Remove on empty queue")
	}
}

func TestRemoveCurrentAtEndClamps(t *testing.T) {
	q := New(item("a"), item("b"))
	q.SetIndex(1)
	q.Remove(1)
	if q.Index() != 0 {
		t.Fatalf("index = %d, want 0", q.Index())
	}
	if cur, _ := q.Current(); cur.ID != "a" {
		t.Fatalf("current = %q", cur.ID)
	}
}

func TestReplaceResets(t *testing.T) {
	q := New(item("a"), item("b"))
	q.SetIndex(1)
	q.Replace(item("x"))
	if q.Len() != 1 || q.Index() != 0 {
		t.Fatalf("len=%d index=%d", q.Len(), q.Index())
	}
	if cur, _ := q.Current(); cur.ID != "x" {
		t.Fatalf("current = %q", cur.ID)
	}
	q.Replace()
	if q.Len() != 0 || q.Index() != 0 {
		t.Fatalf("empty replace: len=%d index=%d", q.Len(), q.Index())
	}
}

func TestItemsIsACopy(t *testing.T) {
	q := New(item("a"))
	items := q.Items()
	items[0].ID = "mutated"
	if cur, _ := q.Current(); cur.ID != "a" {
		t.Fatalf("Items exposed internal storage: current = %q", cur.ID)
	}
}
