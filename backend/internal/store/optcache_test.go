package store

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	"lumbercalc/backend/internal/solver"
)

const (
	fixtureCanonical = `{"version":1,"document":{"schemaVersion":1,"units":"in","pieces":[{"id":"aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee","name":"stud","materialId":"11111111-2222-4333-8444-555555555555","roughCut":false,"lengthIn":96,"continuity":{"x":true,"y":false,"z":false},"transform":{"positionIn":[0,0,0],"rotationDeg":[0,0,0]}}],"connections":[]},"flags":{"kerfIn":"0","basis":"nominal"},"prices":[{"materialId":"11111111-2222-4333-8444-555555555555","lengthIn":"96","cents":499}]}`
	fixtureHash      = "899652c0d31603223745915f78a0261b52c5cb5ee258ea9a826a8507a6a48031"
)

func TestInputHashPinsCanonicalJSON(t *testing.T) {
	in := hashFixture(t, "499")
	body, err := canonicalInput(in)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != fixtureCanonical {
		t.Fatalf("canonical input\n got %s\nwant %s", body, fixtureCanonical)
	}
	hash, err := inputHash(in)
	if err != nil {
		t.Fatal(err)
	}
	if hash.String() != fixtureHash {
		t.Fatalf("hash = %s, want %s", hash, fixtureHash)
	}

	cheaper, err := inputHash(hashFixture(t, "450"))
	if err != nil {
		t.Fatal(err)
	}
	if cheaper == hash {
		t.Fatal("a different price list gave the same hash")
	}

	in.prices = nil
	body, err = canonicalInput(in)
	if err != nil {
		t.Fatal(err)
	}
	if want := `"prices":[]}`; string(body[len(body)-len(want):]) != want {
		t.Fatalf("no prices encodes as %s", body)
	}
}

func TestPlanMemoSharesOneSearchPerHash(t *testing.T) {
	m := newPlanMemo()
	key := InputHash{sum: [32]byte{1}}
	var searches atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	search := func(ctx context.Context) (Solution, error) {
		if searches.Add(1) == 1 {
			close(started)
			<-release
		}
		if ctx.Err() != nil {
			return Solution{}, ctx.Err()
		}
		return Solution{}, nil
	}

	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	leader := make(chan error, 1)
	go func() {
		_, err := m.take(leaderCtx, key, search)
		leader <- err
	}()
	<-started
	cancelLeader()

	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.take(gone, key, search); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled waiter err = %v, want context.Canceled", err)
	}

	waiter := make(chan error, 1)
	go func() {
		_, err := m.take(context.Background(), key, search)
		waiter <- err
	}()
	close(release)
	if err := <-leader; err != nil {
		t.Fatalf("leader err = %v, want the search to ignore its cancelled ctx", err)
	}
	if err := <-waiter; err != nil {
		t.Fatalf("waiter err = %v", err)
	}
	if _, err := m.take(context.Background(), key, search); err != nil {
		t.Fatal(err)
	}
	if n := searches.Load(); n != 1 {
		t.Fatalf("searches = %d, want 1", n)
	}
}

func TestPlanMemoDoesNotKeepAFailure(t *testing.T) {
	m := newPlanMemo()
	key := InputHash{sum: [32]byte{2}}
	boom := errors.New("boom")
	var searches int
	search := func(context.Context) (Solution, error) {
		searches++
		return Solution{}, boom
	}
	for range 2 {
		if _, err := m.take(context.Background(), key, search); !errors.Is(err, boom) {
			t.Fatalf("err = %v, want boom", err)
		}
	}
	if searches != 2 {
		t.Fatalf("searches = %d, want 2", searches)
	}
}

func TestPlanMemoPanicDropsTheSlot(t *testing.T) {
	m := newPlanMemo()
	key := InputHash{sum: [32]byte{3}}
	var running *slot
	recovered := func() (r any) {
		defer func() { r = recover() }()
		_, _ = m.take(context.Background(), key, func(context.Context) (Solution, error) {
			m.mu.Lock()
			running = m.slots[key]
			m.mu.Unlock()
			panic("solver bug")
		})
		return nil
	}()
	if recovered != "solver bug" {
		t.Fatalf("recovered %v, want the search panic", recovered)
	}
	select {
	case <-running.done:
	default:
		t.Fatal("done is still open after the panic")
	}
	if !errors.Is(running.err, errSearchAborted) {
		t.Fatalf("slot err = %v, want errSearchAborted", running.err)
	}
	if _, err := m.take(context.Background(), key, func(context.Context) (Solution, error) {
		return Solution{}, nil
	}); err != nil {
		t.Fatalf("take after panic err = %v, want a new search", err)
	}
}

// hashFixture parses a document with an omitted roughCut and an upper-case id,
// so the pinned bytes come from the document encoder and not from this literal.
func hashFixture(t *testing.T, cents string) OptimizeInput {
	t.Helper()
	var doc Document
	if err := json.Unmarshal([]byte(`{
		"schemaVersion": 1, "units": "in",
		"pieces": [{
			"id": "AAAAAAAA-BBBB-4CCC-8DDD-EEEEEEEEEEEE", "name": "stud",
			"materialId": "11111111-2222-4333-8444-555555555555", "lengthIn": 96,
			"continuity": {"x": true, "y": false, "z": false},
			"transform": {"positionIn": [0, 0, 0], "rotationDeg": [0, 0, 0]}
		}],
		"connections": []
	}`), &doc); err != nil {
		t.Fatal(err)
	}
	basis, err := ParseDimensionBasis("nominal")
	if err != nil {
		t.Fatal(err)
	}
	flags, err := NewOptimizeFlags(solver.Length{}, basis)
	if err != nil {
		t.Fatal(err)
	}
	material, err := ParseMaterialID("11111111-2222-4333-8444-555555555555")
	if err != nil {
		t.Fatal(err)
	}
	length, err := ParseInches("96")
	if err != nil {
		t.Fatal(err)
	}
	price, err := ParseCents(cents)
	if err != nil {
		t.Fatal(err)
	}
	return OptimizeInput{
		Version:  1,
		Document: doc,
		Flags:    flags,
		prices:   []Price{{Key: PriceKey{Material: material, Length: length}, Cents: price}},
	}
}
