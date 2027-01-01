package config

import (
	"sync"
	"testing"
)

func TestStoreMultiInstanceNoOverwriteAndAtomicTempSave(t *testing.T) {
	dir := t.TempDir()
	s1, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s1.Update(func(cfg *Settings) error {
		cfg.Mode = "global"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	updated2, err := s2.Update(func(cfg *Settings) error {
		cfg.AdBlockEnabled = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated2.Mode != "global" || !updated2.AdBlockEnabled {
		t.Fatalf("stale store overwrote concurrent update: mode=%q adblock=%v", updated2.Mode, updated2.AdBlockEnabled)
	}

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			st := s1
			if idx%2 == 1 {
				st = s2
			}
			_, uerr := st.Update(func(cfg *Settings) error {
				cfg.MixedPort = 17890 + (idx % 5)
				return nil
			})
			if uerr != nil {
				t.Errorf("concurrent Update %d failed: %v", idx, uerr)
			}
		}(i)
	}
	wg.Wait()
}
