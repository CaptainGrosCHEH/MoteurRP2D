package economy_test

import (
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/persistence"
)

type statePkg struct {
	World           ecs.Snapshot
	Journal         []persistence.Transaction
	NextTransaction uint64
}

func (s *statePkg) toState() *persistence.State {
	return &persistence.State{World: s.World, Journal: s.Journal, NextTransaction: s.NextTransaction}
}
