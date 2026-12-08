package world

const residentPetInvestmentPercent = 105

type residentPetProjectedStats struct {
	Level   int `json:"level"`
	Attack  int `json:"attack"`
	Defense int `json:"defense"`
	Speed   int `json:"speed"`
	HP      int `json:"hp"`
}

type residentPetForecast struct {
	Slot     int                        `json:"slot"`
	Name     string                     `json:"name"`
	Level    int                        `json:"level"`
	Rebirth  int                        `json:"rebirth"`
	MaxLevel int                        `json:"maxLevel"`
	Source   string                     `json:"growthSource"`
	At120    *residentPetProjectedStats `json:"at120,omitempty"`
	At140    *residentPetProjectedStats `json:"at140,omitempty"`
	measured bool
}

func (w *World) residentPetForecast(pet *Pet) residentPetForecast {
	forecast := residentPetForecast{
		Name: pet.displayName(), Level: pet.Level, Rebirth: pet.Trans, MaxLevel: petMaxLevel(pet), Source: "本服档次与成长率",
	}
	ext := w.petExt(pet)
	growth := ext.Grow
	if measuredResidentGrowth(pet) && len(ext.Real) == 4 {
		growth = ext.Real
		forecast.measured = true
		forecast.Source = "本次成长阶段实测"
	}
	current := derive100([4]float64{float64(pet.Vital), float64(pet.Str), float64(pet.Tgh), float64(pet.Dex)})
	at := func(goal int) *residentPetProjectedStats {
		level := min(goal, forecast.MaxLevel)
		if level < pet.Level {
			return nil
		}
		steps := level - pet.Level
		return &residentPetProjectedStats{
			Level: level, Attack: (current[0] + steps*growth[0]) / 100,
			Defense: (current[1] + steps*growth[1]) / 100, Speed: (current[2] + steps*growth[2]) / 100,
			HP: (current[3] + steps*growth[3]) / 100,
		}
	}
	forecast.At120, forecast.At140 = at(120), at(MaxLevel)
	return forecast
}

func (s *residentPetProjectedStats) trainingValue() int {
	return 5*s.Attack + 4*s.Defense + 2*s.Speed + s.HP
}
