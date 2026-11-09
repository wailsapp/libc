// Copyright 2026 The Libc Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package libc // import "modernc.org/libc"

import (
	"testing"
)

// tlsState is what Rollback restores, plus what it must leave alone.
type tlsState struct {
	c       TLSCheckpoint
	allocas int
	chunks  int
}

func getTLSState(tls *TLS) tlsState {
	return tlsState{tls.Checkpoint(), len(tls.allocas), len(tls.allocaChunks)}
}

// normalCheckpoint returns c with its alloca position normalized by
// allocaNormal, as a region entered before the first chunk existed returns to
// the start of that chunk.
func normalCheckpoint(tls *TLS, c TLSCheckpoint) TLSCheckpoint {
	m := tls.allocaNormal(allocaMark{next: int(c.next), p: c.p, end: c.end})
	c.next, c.p, c.end = uintptr(m.next), m.p, m.end
	return c
}

// deepAllocs makes n levels of TLS.Alloc allocations and alloca regions, big
// enough to cross TLS stack segments and alloca chunks, with a malloc'd alloca
// every 16 levels, and calls f at the bottom. The TLS.Alloc sizes vary, so that
// on the hand-written ports some stack segments are left with room in them.
func deepAllocs(tls *TLS, n int, f func()) {
	if n == 0 {
		f()
		return
	}

	tls.Alloc(deepAllocSize(n))
	tls.AllocaEntry()
	tls.alloca(3000)
	if n%16 == 0 {
		tls.alloca(allocaMaxBump + 1)
	}
	deepAllocs(tls, n-1, f)
	// Not reached when f rolls back: no AllocaExit or Free, as for C frames
	// discarded by longjmp.
}

func deepAllocSize(n int) int { return 200 + n%3*1400 }

// deepAllocsUnwind is like deepAllocs, but its levels unwind normally and their
// TLS.Alloc allocations are small. They would fit in a segment deepAllocs left
// with room in it, if a rollback kept such a segment.
func deepAllocsUnwind(tls *TLS, n int) {
	if n == 0 {
		return
	}

	tls.Alloc(200)
	tls.AllocaEntry()
	tls.alloca(3000)
	if n%16 == 0 {
		tls.alloca(allocaMaxBump + 1)
	}
	deepAllocsUnwind(tls, n-1)
	tls.AllocaExit()
	tls.Free(200)
}

// TestTLSCheckpoint makes a checkpoint, discards deep allocations by rolling
// back to it, repeatedly, and checks that the state is that of the checkpoint,
// that allocations continue from where it was made and that the frames below
// it then unwind normally.
func TestTLSCheckpoint(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	start := getTLSState(tls)
	tls.Alloc(100)
	tls.AllocaEntry()
	tls.alloca(50)
	c := tls.Checkpoint()
	before := getTLSState(tls)
	if g, e := c, before.c; g != e {
		t.Fatalf("got %+v, want %+v", g, e)
	}

	var p1, a1 uintptr
	for i, depth := range []int{0, 1, 17, 200, 3, 200} {
		if err := tls.CheckRollback(c); err != nil {
			t.Fatalf("%d: %v", i, err)
		}

		p := tls.Alloc(200)
		tls.AllocaEntry()
		a := tls.alloca(70)
		if i == 0 {
			p1, a1 = p, a
		}
		// Without the bump region allocas are malloc'd, at any address.
		if p != p1 || allocaBump && a != a1 {
			t.Fatalf("%d: after rollback Alloc=%#x alloca=%#x, want %#x and %#x", i, p, a, p1, a1)
		}

		deepAllocs(tls, depth, func() {
			if err := tls.CheckRollback(c); err != nil {
				t.Fatalf("%d: %v", i, err)
			}

			tls.Rollback(c)
		})
		if g := getTLSState(tls); g.c != before.c || g.allocas != before.allocas {
			t.Fatalf("%d: got %+v, want %+v", i, g, before)
		}
	}

	// Allocations after a rollback reuse what it kept, the TLS.Alloc
	// segments and alloca chunks, and unwind normally back to the state of
	// the checkpoint.
	for i := 0; i < 3; i++ {
		deepAllocsUnwind(tls, 200)
		if g := getTLSState(tls); g.c != before.c || g.allocas != before.allocas {
			t.Fatalf("after deepAllocsUnwind: got %+v, want %+v", g, before)
		}
	}

	// The frames below the checkpoint unwind normally.
	tls.AllocaExit()
	tls.Free(100)
	if g, e := getTLSState(tls), normalCheckpoint(tls, start.c); g.c != e || g.allocas != start.allocas {
		t.Fatalf("got %+v, want %+v", g, e)
	}
}

// TestTLSCheckpointNested rolls back to an inner checkpoint, then to an outer
// one, which also leaves the region of the inner one.
func TestTLSCheckpointNested(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	tls.AllocaEntry()
	tls.alloca(10)
	outer := tls.Checkpoint()
	outerState := getTLSState(tls)
	deepAllocs(tls, 40, func() {
		inner := tls.Checkpoint()
		innerState := getTLSState(tls)
		deepAllocs(tls, 40, func() { tls.Rollback(inner) })
		// Chunks are kept for reuse, so their number may differ.
		if g := getTLSState(tls); g.c != innerState.c || g.allocas != innerState.allocas {
			t.Fatalf("got %+v, want %+v", g, innerState)
		}

		tls.Rollback(outer)
		if err := tls.CheckRollback(inner); err == nil {
			t.Fatal("the inner checkpoint is still live")
		}
	})
	if g := getTLSState(tls); g.c != outerState.c || g.allocas != outerState.allocas {
		t.Fatalf("got %+v, want %+v", g, outerState)
	}

	tls.AllocaExit()
}

// TestTLSCheckpointFirstChunk makes a checkpoint before the first alloca chunk
// exists. After the rollback, alloca continues at the start of that chunk.
func TestTLSCheckpointFirstChunk(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	tls.AllocaEntry()
	c := tls.Checkpoint()
	if c.end != 0 {
		t.Skip("the first chunk exists already")
	}

	var a uintptr
	deepAllocs(tls, 30, func() {
		if allocaBump {
			a = tls.allocaChunks[0].p
		}
		tls.Rollback(c)
	})
	if g := tls.alloca(10); allocaBump && g != a {
		t.Fatalf("got %#x, want %#x", g, a)
	}
	tls.AllocaExit()
}

// TestTLSCheckpointRejected checks that CheckRollback rejects checkpoints that
// are malformed, from another TLS or no longer live, and that neither it nor
// Rollback, which panics, changes the TLS then.
func TestTLSCheckpointRejected(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()

	tls2 := NewTLS()
	defer tls2.Close()

	tls.Alloc(10)
	tls.AllocaEntry()
	tls.alloca(10)
	tls.alloca(allocaMaxBump + 1)

	reject := func(name string, c TLSCheckpoint, want error) {
		t.Helper()
		before := getTLSState(tls)
		if err := tls.CheckRollback(c); err != want {
			t.Errorf("%s: got %v, want %v", name, err, want)
		}
		if g := getTLSState(tls); g != before {
			t.Errorf("%s: CheckRollback changed the TLS to %+v from %+v", name, g, before)
		}
		func() {
			defer func() {
				if e := recover(); e != want {
					t.Errorf("%s: Rollback panicked with %v, want %v", name, e, want)
				}
			}()

			tls.Rollback(c)
		}()
		if g := getTLSState(tls); g != before {
			t.Errorf("%s: Rollback changed the TLS to %+v from %+v", name, g, before)
		}
	}

	good := tls.Checkpoint()
	if err := tls.CheckRollback(good); err != nil {
		t.Fatal(err)
	}

	reject("zero", TLSCheckpoint{}, errTLSCheckpointMalformed)
	reject("other TLS", tls2.Checkpoint(), errTLSCheckpointOtherTLS)

	// A checkpoint whose TLS.Alloc allocation was freed.
	tls.Alloc(20)
	c := tls.Checkpoint()
	tls.Free(20)
	reject("freed", c, errTLSCheckpointNotLive)

	// A checkpoint in a region that was left.
	tls.AllocaEntry()
	tls.alloca(30)
	c = tls.Checkpoint()
	tls.AllocaExit()
	reject("region left", c, errTLSCheckpointNotLive)

	// A checkpoint in a region that was left for another one at the same
	// depth: only the sequence number tells them apart.
	tls.AllocaEntry()
	c = tls.Checkpoint()
	tls.AllocaExit()
	tls.AllocaEntry()
	reject("region replaced", c, errTLSCheckpointNotLive)
	tls.AllocaExit()

	// Damaged checkpoints.
	c = good
	c.stack.sp = 1 << 20
	reject("TLS.Alloc depth", c, errTLSCheckpointNotLive)
	c = good
	c.allocas++
	reject("allocas", c, errTLSCheckpointNotLive)
	c = good
	c.scopes++
	reject("scopes", c, errTLSCheckpointNotLive)
	c = good
	c.scopeSeq++
	reject("scope seq", c, errTLSCheckpointNotLive)
	if allocaBump {
		c = good
		c.p = c.end + 1
		reject("alloca position", c, errTLSCheckpointMalformed)
		c = good
		c.end++
		reject("alloca chunk", c, errTLSCheckpointMalformed)
		c = good
		c.next = 0
		reject("alloca chunk index", c, errTLSCheckpointMalformed)
		// A position after the current one.
		c = good
		c.p += allocaAlign
		reject("alloca position ahead", c, errTLSCheckpointNotLive)
		// A position after that of the region entered after the
		// checkpoint, but not after the current one.
		tls.AllocaEntry()
		tls.alloca(4 * allocaAlign)
		c = good
		c.p += allocaAlign
		reject("alloca position after inner region", c, errTLSCheckpointNotLive)
		tls.AllocaExit()
	}

	if err := tls.CheckRollback(good); err != nil {
		t.Fatal(err)
	}

	tls.AllocaExit()
	tls.Free(10)
}
