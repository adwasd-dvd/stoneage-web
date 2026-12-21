package main

import (
	"encoding/json"
	"net/http"

	"sa/server/internal/data"
	"sa/server/internal/world"
)

// Built once, without a World, account, model, external guide or save store.
// Keep the wire types restricted to the public stoneage-guide exports.
func registerPublicGuide(mux *http.ServeMux, game *data.Game) {
	body, err := json.Marshal(struct {
		Journeys      []world.JourneyFact      `json:"journeys"`
		Drops         []world.MaterialDrop     `json:"drops,omitempty"`
		Stones        []world.MarefiaStoneFact `json:"stones"`
		SocketAdvice  string                   `json:"socketAdvice"`
		Marefia       []world.MarefiaFact      `json:"marefia,omitempty"`
		DarkCave      []world.DarkCaveFact     `json:"darkCave"`
		GrowthAliases []world.PetGrowthAlias   `json:"growthAliases"`
		Growth        []world.PetGrowthFact    `json:"growth"`
		Katan         []world.KatanFishFact    `json:"katan"`
		Schema        string                   `json:"schema"`
		Travel        []world.TravelFact       `json:"travel"`
		Storage       []world.StorageFact      `json:"storage"`
		Materials     []world.MaterialFact     `json:"materials"`
		Brothers      []world.BrothersFact     `json:"brothers"`
		JOT           []world.JOTStopFact      `json:"jot"`
		SOT           []world.IslandStopFact   `json:"sot"`
		Training      []world.TrainingFact     `json:"training"`
		TrioTraining  []world.TrainingFact     `json:"trioTraining"`
		PetTraining   []world.TrainingFact     `json:"petTraining"`
	}{world.JourneyReferences(), world.MaterialDrops(game), world.MarefiaStoneReferences(), world.MarefiaSocketAdvice, world.MarefiaReferences(game.PetTalk), world.DarkCaveReferences(), world.PetGrowthAliases(), world.PetGrowthReferences(), world.KatanFishReferences(), "stoneage.guide.v1", world.TravelReferences(), world.StorageReferences(), world.MaterialReferences(), world.BrothersReferences(), world.JOTReferences(), world.IslandReferences(), world.TrainingReferences(), world.TrioTrainingReferences(), world.PetTrainingReferences()})
	mux.HandleFunc("/guide/v1/catalog.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err != nil {
			http.Error(w, "guide unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if r.Method == http.MethodGet {
			_, _ = w.Write(body)
		}
	})
}
