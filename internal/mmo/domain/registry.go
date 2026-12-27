package domain

import (
	"encoding/json"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

// compiledCommand owns canonical validated arguments independently of the
// incoming bytes. Each invocation receives a fresh typed argument value (even
// if future commands have slices); the callback cannot change a retry's input.
type compiledCommand struct {
	fingerprint func(int64) ([]byte, error)
	apply       func(*r.State) (Result, error)
}

type commandDefinition func(any) (compiledCommand, error)

// defineCommand is the extension point: one typed payload, one deterministic
// handler, and by default a v2 fingerprint of every normalized semantic field.
// Legacy shipped commands supply a v1 fingerprint override; changing either
// format for an existing command would break replay of previously stored IDs.
func defineCommand[T any](kind protocol.CommandType, apply func(*r.State, T) (Result, error), historical func(int64, T) ([]byte, error)) commandDefinition {
	return func(args any) (compiledCommand, error) {
		p, ok := args.(T)
		if !ok {
			return compiledCommand{}, ErrInvalidAction
		}
		canonical, err := json.Marshal(p)
		if err != nil {
			return compiledCommand{}, ErrInvalidAction
		}
		return compiledCommand{
			fingerprint: func(revision int64) ([]byte, error) {
				if historical != nil {
					// Fingerprint overrides are legacy-only. Clone the trusted
					// normalized value rather than retaining caller-owned slices,
					// pointers, or mutable values even in a custom override.
					var fresh T
					if err := json.Unmarshal(canonical, &fresh); err != nil {
						return nil, ErrInvalidAction
					}
					return historical(revision, fresh)
				}
				return normalizedFingerprint(kind, revision, canonical)
			},
			apply: func(s *r.State) (Result, error) {
				var fresh T
				// canonical is owned and generated from a validated typed value,
				// never from raw request JSON. A fresh value isolates retries.
				if err := json.Unmarshal(canonical, &fresh); err != nil {
					return Result{}, ErrInvalidAction
				}
				return apply(s, fresh)
			},
		}, nil
	}
}

// normalizedFingerprint defines the versioned, stable envelope for new M2
// commands. Use concrete DTO fields with fixed JSON names and types, never maps
// of arbitrary user values. Append a new command type rather than changing a
// published command's semantics or field tags under the same fingerprint.
func normalizedFingerprint(kind protocol.CommandType, revision int64, payload json.RawMessage) ([]byte, error) {
	return json.Marshal(struct {
		Version  int                  `json:"version"`
		Revision int64                `json:"revision"`
		Type     protocol.CommandType `json:"type"`
		Payload  json.RawMessage      `json:"payload"`
	}{2, revision, kind, payload})
}

// M1 stored receipts use version 1, with flat row/col/crop_id even for water
// and harvest. Preserve the exact canonical JSON bytes and field order.
func legacyFieldFingerprint(kind protocol.CommandType, revision int64, p targetPayload) ([]byte, error) {
	return json.Marshal(struct {
		Version  int                  `json:"version"`
		Revision int64                `json:"revision"`
		Type     protocol.CommandType `json:"type"`
		Row      int                  `json:"row"`
		Col      int                  `json:"col"`
		CropID   int                  `json:"crop_id"`
	}{1, revision, kind, p.Row, p.Col, p.CropID})
}

func legacyFieldDefinition[T any](kind protocol.CommandType, toTarget func(T) targetPayload) commandDefinition {
	return defineCommand(kind, func(s *r.State, p T) (Result, error) {
		return applyCommand(s, string(kind), toTarget(p))
	}, func(revision int64, p T) ([]byte, error) {
		return legacyFieldFingerprint(kind, revision, toTarget(p))
	})
}

func sowTarget(p protocol.SowPayload) targetPayload {
	return targetPayload{Row: p.Row, Col: p.Col, CropID: int(p.CropID)}
}
func tileTarget(p protocol.TilePayload) targetPayload {
	return targetPayload{Row: p.Row, Col: p.Col}
}

// Closed, static allowlist. No generic interaction/action or state mutation
// accepts client-generated quantities, prices, positions, or snapshots.
var commandRegistry = map[protocol.CommandType]commandDefinition{
	protocol.CommandSow:               legacyFieldDefinition(protocol.CommandSow, sowTarget),
	protocol.CommandWater:             legacyFieldDefinition(protocol.CommandWater, tileTarget),
	protocol.CommandHarvest:           legacyFieldDefinition(protocol.CommandHarvest, tileTarget),
	protocol.CommandHoe:               defineCommand(protocol.CommandHoe, applyHoe, nil),
	protocol.CommandClear:             defineCommand(protocol.CommandClear, applyClear, nil),
	protocol.CommandRefill:            defineCommand(protocol.CommandRefill, applyRefill, nil),
	protocol.CommandWaterPattern:      defineCommand(protocol.CommandWaterPattern, applyWaterPattern, nil),
	protocol.CommandStrikeSurface:     defineCommand(protocol.CommandStrikeSurface, applyStrikeSurface, nil),
	protocol.CommandBuildAcquire:      defineCommand(protocol.CommandBuildAcquire, applyBuildAcquire, nil),
	protocol.CommandBuildPlace:        defineCommand(protocol.CommandBuildPlace, applyBuildPlace, nil),
	protocol.CommandBuildMove:         defineCommand(protocol.CommandBuildMove, applyBuildMove, nil),
	protocol.CommandBuildReclaim:      defineCommand(protocol.CommandBuildReclaim, applyBuildReclaim, nil),
	protocol.CommandTreeBuy:           defineCommand(protocol.CommandTreeBuy, applyTreeBuy, nil),
	protocol.CommandTreePlace:         defineCommand(protocol.CommandTreePlace, applyTreePlace, nil),
	protocol.CommandTreeMove:          defineCommand(protocol.CommandTreeMove, applyTreeMove, nil),
	protocol.CommandTreeReturn:        defineCommand(protocol.CommandTreeReturn, applyTreeReturn, nil),
	protocol.CommandShip:              defineCommand(protocol.CommandShip, applyShip, nil),
	protocol.CommandWithdrawShip:      defineCommand(protocol.CommandWithdrawShip, applyWithdrawShip, nil),
	protocol.CommandWarehouseDeposit:  defineCommand(protocol.CommandWarehouseDeposit, applyWarehouseDeposit, nil),
	protocol.CommandWarehouseWithdraw: defineCommand(protocol.CommandWarehouseWithdraw, applyWarehouseWithdraw, nil),
	protocol.CommandFarmProcess:       defineCommand(protocol.CommandFarmProcess, applyFarmProcess, nil),
	protocol.CommandCutFodder:         defineCommand(protocol.CommandCutFodder, applyCutFodder, nil),
	protocol.CommandStallMaterialSell: defineCommand(protocol.CommandStallMaterialSell, applyStallMaterialSell, nil),
	protocol.CommandLegacyBatchStart:  defineCommand(protocol.CommandLegacyBatchStart, applyLegacyBatchStart, nil),
	protocol.CommandLegacyBatchSell:   defineCommand(protocol.CommandLegacyBatchSell, applyLegacyBatchSell, nil),
	protocol.CommandPenFeed:           defineCommand(protocol.CommandPenFeed, applyPenFeed, nil),
	protocol.CommandPenFeedNext:       defineCommand(protocol.CommandPenFeedNext, applyPenFeedNext, nil),
	protocol.CommandPenCollect:        defineCommand(protocol.CommandPenCollect, applyPenCollect, nil),
	protocol.CommandHiveCollect:       defineCommand(protocol.CommandHiveCollect, applyHiveCollect, nil),
	protocol.CommandHiveUpgrade:       defineCommand(protocol.CommandHiveUpgrade, applyHiveUpgrade, nil),
	protocol.CommandPenBuy:            defineCommand(protocol.CommandPenBuy, applyPenBuy, nil),
	protocol.CommandPenUpgrade:        defineCommand(protocol.CommandPenUpgrade, applyPenUpgrade, nil),
	protocol.CommandPenConvert:        defineCommand(protocol.CommandPenConvert, applyPenConvert, nil),
	protocol.CommandPenRetire:         defineCommand(protocol.CommandPenRetire, applyPenRetire, nil),
	protocol.CommandHiveBuy:           defineCommand(protocol.CommandHiveBuy, applyHiveBuy, nil),
	protocol.CommandHivePlace:         defineCommand(protocol.CommandHivePlace, applyHivePlace, nil),
	protocol.CommandHiveMove:          defineCommand(protocol.CommandHiveMove, applyHiveMove, nil),
	protocol.CommandHiveReturn:        defineCommand(protocol.CommandHiveReturn, applyHiveReturn, nil),
	protocol.CommandTownTrade:         defineCommand(protocol.CommandTownTrade, applyTownTrade, nil),
	protocol.CommandLocalOrder:        defineCommand(protocol.CommandLocalOrder, applyLocalOrder, nil),
	protocol.CommandResidentDelivery:  defineCommand(protocol.CommandResidentDelivery, applyResidentDelivery, nil),
	protocol.CommandMarketDeposit:     defineCommand(protocol.CommandMarketDeposit, applyMarketDeposit, nil),
	protocol.CommandMarketWithdraw:    defineCommand(protocol.CommandMarketWithdraw, applyMarketWithdraw, nil),
	protocol.CommandMarketReprice:     defineCommand(protocol.CommandMarketReprice, applyMarketReprice, nil),
	protocol.CommandMarketOpen:        defineCommand(protocol.CommandMarketOpen, applyMarketOpen, nil),
	protocol.CommandMarketClose:       defineCommand(protocol.CommandMarketClose, applyMarketClose, nil),
	protocol.CommandMarketCollect:     defineCommand(protocol.CommandMarketCollect, applyMarketCollect, nil),
	protocol.CommandFairEntry:         defineCommand(protocol.CommandFairEntry, applyFairEntry, nil),
	protocol.CommandFairReturn:        defineCommand(protocol.CommandFairReturn, applyFairReturn, nil),
	protocol.CommandFairOrder:         defineCommand(protocol.CommandFairOrder, applyFairOrder, nil),
	protocol.CommandFairClaim:         defineCommand(protocol.CommandFairClaim, applyFairClaim, nil),
	protocol.CommandForgeUpgrade:      defineCommand(protocol.CommandForgeUpgrade, applyForgeUpgrade, nil),
	protocol.CommandFurnitureBuy:      defineCommand(protocol.CommandFurnitureBuy, applyFurnitureBuy, nil),
	protocol.CommandFurniturePlace:    defineCommand(protocol.CommandFurniturePlace, applyFurniturePlace, nil),
	protocol.CommandFurnitureMove:     defineCommand(protocol.CommandFurnitureMove, applyFurnitureMove, nil),
	protocol.CommandFurnitureReclaim:  defineCommand(protocol.CommandFurnitureReclaim, applyFurnitureReclaim, nil),
	protocol.CommandKitchenStart:      defineCommand(protocol.CommandKitchenStart, applyKitchenStart, nil),
	protocol.CommandKitchenCollect:    defineCommand(protocol.CommandKitchenCollect, applyKitchenCollect, nil),
	protocol.CommandSiloDeposit:       defineCommand(protocol.CommandSiloDeposit, applySiloDeposit, nil),
	protocol.CommandSiloWithdraw:      defineCommand(protocol.CommandSiloWithdraw, applySiloWithdraw, nil),
	protocol.CommandSiloToggleAuto:    defineCommand(protocol.CommandSiloToggleAuto, applySiloToggle, nil),
	protocol.CommandGreenhouseSeed:    defineCommand(protocol.CommandGreenhouseSeed, applyGreenhouseSeed, nil),
	protocol.CommandStationStart:      defineCommand(protocol.CommandStationStart, applyStationStart, nil),
	protocol.CommandStationCollect:    defineCommand(protocol.CommandStationCollect, applyStationCollect, nil),
	protocol.CommandWateringUpgrade:   defineCommand(protocol.CommandWateringUpgrade, applyWateringUpgrade, nil),

	protocol.CommandGardenDonate:       defineCommand(protocol.CommandGardenDonate, applyGardenDonate, nil),
	protocol.CommandGardenClaim:        defineCommand(protocol.CommandGardenClaim, applyGardenClaim, nil),
	protocol.CommandGardenInauguration: defineCommand(protocol.CommandGardenInauguration, applyGardenInauguration, nil),
	protocol.CommandResidentGreet:      defineCommand(protocol.CommandResidentGreet, applyResidentGreet, nil),
	protocol.CommandResidentStory:      defineCommand(protocol.CommandResidentStory, applyResidentStory, nil),
	protocol.CommandResidentGift:       defineCommand(protocol.CommandResidentGift, applyResidentGift, nil),
	protocol.CommandResidentPin:        defineCommand(protocol.CommandResidentPin, applyResidentPin, nil),
	protocol.CommandCollectionClaim:    defineCommand(protocol.CommandCollectionClaim, applyCollectionClaim, nil),
	protocol.CommandCollectionObserve:  defineCommand(protocol.CommandCollectionObserve, applyCollectionObserve, nil),
}

func compileCommand(cmd Command) (compiledCommand, error) {
	return compileCommandWithNature(cmd, NatureReadiness{})
}
func compileCommandWithNature(cmd Command, nature NatureReadiness) (compiledCommand, error) {
	kind := protocol.CommandType(cmd.Type)
	def, ok := commandRegistry[kind]
	if !ok {
		return compiledCommand{}, ErrInvalidAction
	}
	p, err := protocol.DecodeCommandPayload(protocol.CommandRequest{Type: kind, Payload: cmd.Payload})
	if err != nil {
		return compiledCommand{}, ErrInvalidAction
	}
	// Only these two handlers use trusted boot policy. The canonical
	// normalized fingerprint stays identical for old collection_claim and all
	// other commands; readiness is never a client argument or receipt hash.
	switch kind {
	case protocol.CommandCollectionClaim:
		def = defineCommand(kind, func(s *r.State, p protocol.CollectionClaimPayload) (Result, error) {
			return applyCollectionClaimWithNature(s, p, nature)
		}, nil)
	case protocol.CommandCollectionObserve:
		def = defineCommand(kind, func(s *r.State, p protocol.CollectionObservePayload) (Result, error) {
			return applyCollectionObserveWithNature(s, p, nature)
		}, nil)
	}
	return def(p)
}
