package workload

import "testing"

func TestInstance(t *testing.T) {
	i := New(nil)
	a, err := i.Do(t.Context(), Request{Iterations: 10})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := i.Do(t.Context(), Request{Iterations: 10})
	if a.InstanceID != b.InstanceID || a.Count != 1 || b.Count != 2 || a.Hash != b.Hash {
		t.Fatalf("state not kept: %+v %+v", a, b)
	}

	i.Reset()
	c, _ := i.Do(t.Context(), Request{Iterations: 11})
	if c.InstanceID == a.InstanceID || c.Count != 1 || c.Hash == a.Hash {
		t.Fatalf("reset failed: %+v", c)
	}

	if _, err := i.Do(t.Context(), Request{Table: "ProductCatalog"}); err == nil {
		t.Fatal("table accepted without a DynamoDB client")
	}

	for _, n := range []int{-1, MaxIterations + 1} {
		if _, err := i.Do(t.Context(), Request{Iterations: n}); err == nil {
			t.Fatalf("iterations=%d accepted", n)
		}
	}
}
