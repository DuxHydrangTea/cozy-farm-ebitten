package domain

import (
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// CommandLocation is server-side admission policy, not a wire field. Unknown
// future commands must be explicitly classified before location admission.
type CommandLocation uint8

const (
	LocationUnsupported CommandLocation = iota
	LocationFarm
	LocationTown
	LocationJournal  // explicit anywhere F2 commands
	LocationInterior // disabled online until a separate authoritative actor exists
)

func LocationsForCommand(kind protocol.CommandType) CommandLocation {
	switch kind {
	case protocol.CommandTownTrade, protocol.CommandResidentDelivery, protocol.CommandTreeBuy,
		protocol.CommandMarketDeposit, protocol.CommandMarketWithdraw, protocol.CommandMarketReprice, protocol.CommandMarketOpen, protocol.CommandMarketClose, protocol.CommandMarketCollect,
		protocol.CommandFairEntry, protocol.CommandFairReturn, protocol.CommandFairOrder, protocol.CommandFairClaim,
		protocol.CommandForgeUpgrade, protocol.CommandKitchenStart, protocol.CommandKitchenCollect,
		protocol.CommandGardenDonate, protocol.CommandGardenClaim, protocol.CommandGardenInauguration,
		protocol.CommandResidentGreet, protocol.CommandResidentGift, protocol.CommandCollectionObserve:
		return LocationTown
	case protocol.CommandResidentStory, protocol.CommandResidentPin, protocol.CommandCollectionClaim:
		return LocationJournal
	case protocol.CommandFurnitureBuy, protocol.CommandFurniturePlace, protocol.CommandFurnitureMove, protocol.CommandFurnitureReclaim:
		return LocationInterior
	case protocol.CommandSow, protocol.CommandWater, protocol.CommandHarvest, protocol.CommandHoe, protocol.CommandClear, protocol.CommandRefill, protocol.CommandWaterPattern, protocol.CommandStrikeSurface,
		protocol.CommandBuildAcquire, protocol.CommandBuildPlace, protocol.CommandBuildMove, protocol.CommandBuildReclaim,
		protocol.CommandTreePlace, protocol.CommandTreeMove, protocol.CommandTreeReturn,
		protocol.CommandShip, protocol.CommandWithdrawShip, protocol.CommandWarehouseDeposit, protocol.CommandWarehouseWithdraw, protocol.CommandFarmProcess, protocol.CommandCutFodder,
		protocol.CommandStallMaterialSell, protocol.CommandLegacyBatchStart, protocol.CommandLegacyBatchSell,
		protocol.CommandPenFeed, protocol.CommandPenFeedNext, protocol.CommandPenCollect, protocol.CommandHiveCollect, protocol.CommandHiveUpgrade,
		protocol.CommandPenBuy, protocol.CommandPenUpgrade, protocol.CommandPenConvert, protocol.CommandPenRetire,
		protocol.CommandHiveBuy, protocol.CommandHivePlace, protocol.CommandHiveMove, protocol.CommandHiveReturn,
		protocol.CommandSiloDeposit, protocol.CommandSiloWithdraw, protocol.CommandSiloToggleAuto, protocol.CommandGreenhouseSeed, protocol.CommandStationStart, protocol.CommandStationCollect, protocol.CommandWateringUpgrade,
		protocol.CommandLocalOrder:
		return LocationFarm
	}
	return LocationUnsupported
}

// TownCommandPose is a detached value captured from a current authenticated
// server lease. It is NEVER decoded from a client payload. The caller owns
// mode/lease authentication and the account admission gate.
type TownCommandPose struct {
	Position world.Vec
	Facing   protocol.Direction
}

func validTownFacing(f protocol.Direction) bool {
	switch f {
	case protocol.DirectionUp, protocol.DirectionDown, protocol.DirectionLeft, protocol.DirectionRight:
		return true
	}
	return false
}

// projectTown opens the actual native travel projection only on a disposable
// already-settled State. The persistent farm stays at its real gate checkpoint.
// TryTravel changes only Player, TownVisit, transient treeZoneEpoch and
// version selection (V12 remains V12). Never serialize this temporary view.
func projectTown(s *r.State, pose TownCommandPose) (func() error, error) {
	if s == nil || s.InTown() || s.InInterior() || !s.UnitEconomyActive() || !s.NearTravel() || !validTownFacing(pose.Facing) || !r.TownSweepClear(pose.Position, pose.Position) {
		return nil, ErrInvalidAction
	}
	player, version := s.Player, s.Version
	if !s.TryTravel() || !s.InTown() || s.InInterior() || s.Version != version {
		return nil, ErrInvalidAction
	}
	visit := *s.TownVisit
	s.Player = pose.Position
	// The same canonical native route validator catches disconnected or invalid
	// positions even if a future navigator regression produces one.
	if s.Routes() != "" {
		return nil, ErrInvalidAction
	}
	return func() error {
		// Whitelisted actions must not change location or perform a portal action.
		if !s.InTown() || s.InInterior() || *s.TownVisit != visit || s.Player != pose.Position || s.Version != version {
			return ErrInvalidAction
		}
		// Keep the precise persisted gate position, not TryTravel's preferred
		// return tile, and keep all legitimate durable economics/progress.
		s.Player = player
		s.TownVisit = nil
		if s.InInterior() || !s.NearTravel() || s.Routes() != "" {
			return ErrInvalidAction
		}
		return nil
	}, nil
}
