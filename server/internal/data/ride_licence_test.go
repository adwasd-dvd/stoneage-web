package data

import "testing"

func TestRideTableLicenceWords(t *testing.T) {
	const pet = 104118
	for _, bit := range []int{0, 31, 32, 63, 64, 95, 96} {
		r := Ride{PetList: make([]int, bit+1), NewRideNo: [][]int{make([]int, bit+1)}}
		r.PetList[bit], r.NewRideNo[0][bit] = pet, 104131
		if bit == 96 {
			if r.LicenceIndex(pet) != -1 || r.Sprite(100000, 0, pet, [3]uint32{^uint32(0), ^uint32(0), ^uint32(0)}) != 0 {
				t.Error("fourth word should be unavailable")
			}
			continue
		}
		if got := r.LicenceIndex(pet); got != bit {
			t.Errorf("bit %d: index %d", bit, got)
		}
		for word := range 3 {
			var licence [3]uint32
			licence[word] = 1 << (bit % 32)
			want := 0
			if word == bit/32 {
				want = 104131
			}
			if got := r.Sprite(100000, 0, pet, licence); got != want {
				t.Errorf("bit %d word %d: sprite %d, want %d", bit, word, got, want)
			}
		}
	}
}

func TestRideTableLicencePlaceholders(t *testing.T) {
	r := Ride{PetList: []int{-1, 0, 104118}, NewRideNo: [][]int{{101, 102}}}
	for _, pet := range []int{-1, 0} {
		if r.LicenceIndex(pet) != -1 || r.Sprite(100000, 0, pet, [3]uint32{7}) != 0 {
			t.Errorf("placeholder %d was treated as a pet", pet)
		}
	}
	if r.Sprite(100000, 0, 104118, [3]uint32{7}) != 0 {
		t.Error("missing rider artwork should not select a sprite")
	}
}
