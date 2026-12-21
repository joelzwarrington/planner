package syncer

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// memory is a provider that holds items in memory.
type memory struct {
	log     []entry // oldest first
	next    int     // for making revisions, which are never reused
	failPut int     // fail after this many calls to Put, if not 0
	before  func()  // called once, before the next Put or Delete
}

type entry struct {
	Item
	deleted bool
}

func (m *memory) current() map[string]entry {
	items := make(map[string]entry)
	for _, e := range m.log {
		items[e.ID] = e
	}
	return items
}

func (m *memory) texts() []string {
	var texts []string
	for _, e := range m.current() {
		if !e.deleted {
			texts = append(texts, e.Text)
		}
	}
	slices.Sort(texts)
	return texts
}

func (m *memory) Changes(_ context.Context, cursor string) (Changes, error) {
	since := 0
	if cursor != "" && cursor != "start" {
		i := slices.IndexFunc(m.log, func(e entry) bool { return e.Revision == cursor })
		if i < 0 {
			return Changes{}, ErrUnknownCursor
		}
		since = i + 1
	}
	c := Changes{Cursor: "start"}
	if len(m.log) > 0 {
		c.Cursor = m.log[len(m.log)-1].Revision
	}
	current := m.current()
	for _, e := range m.log[since:] {
		if current[e.ID] != e {
			continue
		}
		if e.deleted {
			c.Deleted = append(c.Deleted, e.ID)
		} else {
			c.Items = append(c.Items, e.Item)
		}
	}
	return c, nil
}

func (m *memory) write(e entry, revision string) (Item, error) {
	if f := m.before; f != nil {
		m.before = nil
		f()
	}
	old, exists := m.current()[e.ID]
	exists = exists && !old.deleted
	if exists != (revision != "") || exists && old.Revision != revision {
		return Item{}, ErrConflict
	}
	m.next++
	e.Revision = fmt.Sprint("r", m.next)
	m.log = append(m.log, e)
	return e.Item, nil
}

func (m *memory) Put(_ context.Context, item Item) (Item, error) {
	if m.failPut > 0 {
		if m.failPut--; m.failPut == 0 {
			return Item{}, errors.New("offline")
		}
	}
	return m.write(entry{Item: item}, item.Revision)
}

func (m *memory) Delete(_ context.Context, id, revision string) error {
	_, err := m.write(entry{Item: Item{ID: id}, deleted: true}, revision)
	return err
}

// client is a place that syncs with a provider.
type client struct {
	items []Item
	state State
}

func copyItem(item Item, taken func(string) bool) (Item, error) {
	id := item.ID + "/" + item.Text
	for taken(id) {
		id += "+"
	}
	return Item{ID: id, Text: item.Text}, nil
}

func (c *client) sync(t *testing.T, p Provider) Result {
	t.Helper()
	r, err := Sync(t.Context(), p, c.items, c.state, Options{Copy: copyItem})
	if err != nil {
		t.Fatal(err)
	}
	c.items, c.state = r.Items, r.State
	return r
}

func (c *client) set(id, text string) {
	for i := range c.items {
		if c.items[i].ID == id {
			c.items[i].Text = text
			return
		}
	}
	c.items = append(c.items, Item{ID: id, Text: text})
}

func (c *client) remove(id string) {
	c.items = slices.DeleteFunc(slices.Clone(c.items), func(i Item) bool { return i.ID == id })
}

func (c *client) texts() []string {
	var texts []string
	for _, item := range c.items {
		texts = append(texts, item.Text)
	}
	slices.Sort(texts)
	return texts
}

func check(t *testing.T, what string, got []string, want string) {
	t.Helper()
	if s := strings.Join(got, " "); s != want {
		t.Errorf("%s: got %q, want %q", what, s, want)
	}
}

func TestSync(t *testing.T) {
	// Both clients start with a1 and b1.
	tests := []struct {
		name string
		one  func(*client) // synced first
		two  func(*client)
		want string
	}{
		{"nothing", func(*client) {}, func(*client) {}, "a1 b1"},
		{"create", func(c *client) { c.set("c", "c1") }, func(c *client) { c.set("d", "d1") }, "a1 b1 c1 d1"},
		{"create the same", func(c *client) { c.set("c", "c1") }, func(c *client) { c.set("c", "c1") }, "a1 b1 c1"},
		{"create different with same ID", func(c *client) { c.set("c", "c1") }, func(c *client) { c.set("c", "c2") }, "a1 b1 c1 c2"},
		{"update different items", func(c *client) { c.set("a", "a2") }, func(c *client) { c.set("b", "b2") }, "a2 b2"},
		{"update the same item", func(c *client) { c.set("a", "a2") }, func(c *client) { c.set("a", "a3") }, "a2 a3 b1"},
		{"update to the same", func(c *client) { c.set("a", "a2") }, func(c *client) { c.set("a", "a2") }, "a2 b1"},
		{"delete", func(c *client) { c.remove("a") }, func(*client) {}, "b1"},
		{"delete from the other", func(*client) {}, func(c *client) { c.remove("a") }, "b1"},
		{"delete both", func(c *client) { c.remove("a") }, func(c *client) { c.remove("a") }, "b1"},
		{"update beats earlier delete", func(c *client) { c.remove("a") }, func(c *client) { c.set("a", "a2") }, "a2 b1"},
		{"update beats later delete", func(c *client) { c.set("a", "a2") }, func(c *client) { c.remove("a") }, "a2 b1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &memory{}
			var one, two client
			one.set("a", "a1")
			one.set("b", "b1")
			one.sync(t, p)
			two.sync(t, p)

			tt.one(&one)
			tt.two(&two)
			one.sync(t, p)
			two.sync(t, p)
			one.sync(t, p)

			check(t, "one", one.texts(), tt.want)
			check(t, "two", two.texts(), tt.want)
			check(t, "remote", p.texts(), tt.want)
			if r := one.sync(t, p); len(r.Changes) != 0 {
				t.Errorf("syncing again changed %v", r.Changes)
			}
		})
	}
}

func TestSyncKeepsOrder(t *testing.T) {
	p := &memory{}
	var one, two client
	one.set("z", "z1")
	one.set("a", "a1")
	one.sync(t, p)
	two.sync(t, p)
	two.set("z", "z2")
	two.set("b", "b1")
	two.sync(t, p)
	one.sync(t, p)
	var got []string
	for _, item := range one.items {
		got = append(got, item.Text)
	}
	check(t, "order", got, "z2 a1 b1")
}

func TestSyncConcurrentChange(t *testing.T) {
	p := &memory{}
	var one, two client
	one.set("a", "a1")
	one.sync(t, p)
	two.sync(t, p)

	one.set("a", "a2")
	two.set("a", "a3")
	p.before = func() { two.sync(t, p) }
	one.sync(t, p)
	two.sync(t, p)
	check(t, "one", one.texts(), "a2 a3")
	check(t, "two", two.texts(), "a2 a3")
}

func TestSyncInterrupted(t *testing.T) {
	for _, stored := range []string{"nothing", "items", "all"} {
		t.Run(stored, func(t *testing.T) {
			p := &memory{}
			var one, two client
			two.set("x", "x1")
			two.sync(t, p)
			for _, id := range []string{"a", "b", "c"} {
				one.set(id, id+"1")
			}
			p.failPut = 2
			r, err := Sync(t.Context(), p, one.items, one.state, Options{Copy: copyItem})
			if err == nil {
				t.Fatal("got no error")
			}
			if stored != "nothing" {
				one.items = r.Items
			}
			if stored == "all" {
				one.state = r.State
			}
			one.sync(t, p)
			check(t, "one", one.texts(), "a1 b1 c1 x1")
			check(t, "remote", p.texts(), "a1 b1 c1 x1")
		})
	}
}

func TestSyncAfterRestore(t *testing.T) {
	p := &memory{}
	var one, two client
	one.set("a", "a1")
	one.set("b", "b1")
	one.set("c", "c1")
	one.sync(t, p)
	backup := slices.Clone(p.log)

	one.set("a", "a2")
	one.set("new", "new1")
	one.remove("b")
	one.sync(t, p)
	two.sync(t, p)

	// The service loses all but the first sync, then changes in other ways.
	p.log = backup
	var three client
	three.sync(t, p)
	three.set("other", "other1")
	three.sync(t, p)

	one.sync(t, p)
	two.sync(t, p)
	one.sync(t, p)
	// Both versions of a are kept, once, and b is back.
	want := "a1 a2 b1 c1 new1 other1"
	check(t, "one", one.texts(), want)
	check(t, "two", two.texts(), want)
	check(t, "remote", p.texts(), want)
}

// A service that is restored to before any items were sent still knows the
// cursor from that time.
func TestSyncAfterRestoreToEmpty(t *testing.T) {
	p := &memory{}
	var one client
	one.set("a", "a1")
	one.sync(t, p)
	p.log = nil
	one.sync(t, p)
	check(t, "one", one.texts(), "a1")
	check(t, "remote", p.texts(), "a1")
}

func TestSyncDryRun(t *testing.T) {
	p := &memory{}
	var one, two client
	one.set("a", "a1")
	one.sync(t, p)
	two.set("b", "b1")
	r, err := Sync(t.Context(), p, two.items, two.state, Options{Copy: copyItem, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range r.Changes {
		got = append(got, fmt.Sprint(c.Op, c.Sent, c.Item.Text))
	}
	check(t, "changes", got, "createfalsea1 createtrueb1")
	check(t, "remote", p.texts(), "a1")
}

// Whatever happens, clients end up with the same items.
func TestSyncRandom(t *testing.T) {
	for seed := range uint64(300) {
		rnd := rand.New(rand.NewPCG(seed, 0))
		p := &memory{}
		clients := make([]client, 3)
		for step := range 60 {
			c := &clients[rnd.IntN(len(clients))]
			id := fmt.Sprint(rnd.IntN(5))
			switch rnd.IntN(4) {
			case 0:
				c.sync(t, p)
			case 1:
				c.remove(id)
			default:
				c.set(id, fmt.Sprint(id, "-", step))
			}
		}
		for range 2 {
			for i := range clients {
				clients[i].sync(t, p)
			}
		}
		for i := range clients {
			if !slices.Equal(clients[i].texts(), p.texts()) {
				t.Fatalf("seed %d: client %d has %v, want %v", seed, i, clients[i].texts(), p.texts())
			}
		}
	}
}
