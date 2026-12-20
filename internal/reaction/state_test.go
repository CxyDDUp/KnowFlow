package reaction

import "testing"

func TestApply(t *testing.T) {
	cases := []struct {
		name                 string
		current, event, want State
		delta                int
		wantErr              bool
	}{
		{"first like", State{}, State{1, true}, State{1, true}, 1, false},
		{"duplicate like", State{1, true}, State{1, true}, State{1, true}, 0, false},
		{"unlike", State{1, true}, State{2, false}, State{2, false}, -1, false},
		{"duplicate unlike", State{2, false}, State{2, false}, State{2, false}, 0, false},
		{"unlike before like", State{}, State{2, false}, State{2, false}, 0, false},
		{"late like", State{2, false}, State{1, true}, State{2, false}, 0, false},
		{"late unlike", State{3, true}, State{2, false}, State{3, true}, 0, false},
		{"same value newer version", State{1, true}, State{3, true}, State{3, true}, 0, false},
		{"new like after unlike", State{2, false}, State{3, true}, State{3, true}, 1, false},
		{"conflict keep true", State{5, true}, State{5, false}, State{5, true}, 0, true},
		{"conflict keep false", State{5, false}, State{5, true}, State{5, false}, 0, true},
		{"zero event version", State{}, State{}, State{}, 0, true},
		{"zero even when stale", State{2, false}, State{0, true}, State{2, false}, 0, true},
		{"version wider than uint32", State{3, true}, State{1 << 40, false}, State{1 << 40, false}, -1, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, delta, err := Apply(tc.current, tc.event)
			if got != tc.want || delta != tc.delta || (err != nil) != tc.wantErr {
				t.Fatalf("Apply(%+v, %+v) = (%+v, %d, %v); want (%+v, %d, error=%t)",
					tc.current, tc.event, got, delta, err, tc.want, tc.delta, tc.wantErr)
			}
		})
	}
}

// Every prefix must match its highest version. The total contribution of
// one user to one article is always 0 or 1, even if a message is replayed.
func TestEveryDeliveryOrder(t *testing.T) {
	events := []State{{1, true}, {2, false}, {3, true}, {4, false}}
	var orders int
	var visit func(int)
	visit = func(i int) {
		if i < len(events) {
			for j := i; j < len(events); j++ {
				events[i], events[j] = events[j], events[i]
				visit(i + 1)
				events[i], events[j] = events[j], events[i]
			}
			return
		}
		orders++
		var current, latest State
		total := 0
		for _, e := range events {
			if e.Version > latest.Version {
				latest = e
			}
			for copyNo := 1; copyNo <= 2; copyNo++ {
				next, delta, err := Apply(current, e)
				total += delta
				wantTotal := 0
				if latest.Liked {
					wantTotal = 1
				}
				if err != nil || next != latest || total != wantTotal {
					t.Fatalf("order=%v event=%v copy=%d got=%v total=%d err=%v want=%v total=%d",
						events, e, copyNo, next, total, err, latest, wantTotal)
				}
				current = next
			}
		}
	}
	visit(0)
	if orders != 24 {
		t.Fatalf("visited %d orders, want 24", orders)
	}
}
