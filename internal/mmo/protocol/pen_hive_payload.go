package protocol

import "math"

const (
	CommandPenBuy     CommandType = "pen_buy"
	CommandPenUpgrade CommandType = "pen_upgrade"
	CommandPenConvert CommandType = "pen_convert"
	CommandPenRetire  CommandType = "pen_retire"
	CommandHiveBuy    CommandType = "hive_buy"
	CommandHivePlace  CommandType = "hive_place"
	CommandHiveMove   CommandType = "hive_move"
	CommandHiveReturn CommandType = "hive_return"
)

type PenConvertPayload struct {
	Row     int    `json:"row" required:"true"`
	Col     int    `json:"col" required:"true"`
	PenID   uint64 `json:"pen_id" required:"true"`
	Confirm bool   `json:"confirm" required:"true"`
}
type PenRetirePayload struct {
	Row      int    `json:"row" required:"true"`
	Col      int    `json:"col" required:"true"`
	PenID    uint64 `json:"pen_id" required:"true"`
	AnimalID int    `json:"animal_id" required:"true"`
	Confirm  bool   `json:"confirm" required:"true"`
}

// A buy purchases exactly one hive: no client-specified amount or price.
type HiveBuyPayload struct{}
type HiveMovePayload struct {
	HiveID uint64      `json:"hive_id" required:"true"`
	From   TilePayload `json:"from" required:"true"`
	To     TilePayload `json:"to" required:"true"`
}
type HiveReturnPayload struct {
	Row     int    `json:"row" required:"true"`
	Col     int    `json:"col" required:"true"`
	HiveID  uint64 `json:"hive_id" required:"true"`
	Confirm bool   `json:"confirm" required:"true"`
}

func (p PenConvertPayload) validate() error {
	if !p.Confirm {
		return ErrorFor(CodeInvalidAction)
	}
	return (PenTargetPayload{Row: p.Row, Col: p.Col, PenID: p.PenID}).validate()
}
func (p PenRetirePayload) validate() error {
	if !p.Confirm || p.AnimalID <= 0 || int64(p.AnimalID) > math.MaxInt32 {
		return ErrorFor(CodeInvalidAction)
	}
	return (PenTargetPayload{Row: p.Row, Col: p.Col, PenID: p.PenID}).validate()
}
func (p HiveMovePayload) validate() error {
	if p.HiveID == 0 {
		return ErrorFor(CodeInvalidAction)
	}
	if err := p.From.validate(); err != nil {
		return err
	}
	return p.To.validate()
}
func (p HiveReturnPayload) validate() error {
	if !p.Confirm {
		return ErrorFor(CodeInvalidAction)
	}
	return (HiveTargetPayload{Row: p.Row, Col: p.Col, HiveID: p.HiveID}).validate()
}
