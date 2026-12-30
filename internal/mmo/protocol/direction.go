package protocol

// IsFacingDirection accepts only the four public sprite orientations.
func IsFacingDirection(d Direction) bool {
	switch d {
	case DirectionUp, DirectionDown, DirectionLeft, DirectionRight:
		return true
	}
	return false
}

// IsMoveDirection accepts eight non-neutral input directions; Stop is explicit.
func IsMoveDirection(d Direction) bool {
	if IsFacingDirection(d) {
		return true
	}
	switch d {
	case DirectionUpLeft, DirectionUpRight, DirectionDownLeft, DirectionDownRight:
		return true
	}
	return false
}

// DirectionVector is the common authority/client unit movement vector.
// Diagonal steps have the same Euclidean speed as cardinal steps.
func DirectionVector(d Direction) (dx, dy float64) {
	const diag = 0.7071067811865475244
	switch d {
	case DirectionUp:
		return 0, -1
	case DirectionDown:
		return 0, 1
	case DirectionLeft:
		return -1, 0
	case DirectionRight:
		return 1, 0
	case DirectionUpLeft:
		return -diag, -diag
	case DirectionUpRight:
		return diag, -diag
	case DirectionDownLeft:
		return -diag, diag
	case DirectionDownRight:
		return diag, diag
	}
	return 0, 0
}

// FacingDirection maps diagonal movement to the vertical sprite row deterministically.
func FacingDirection(d Direction) Direction {
	switch d {
	case DirectionUpLeft, DirectionUpRight:
		return DirectionUp
	case DirectionDownLeft, DirectionDownRight:
		return DirectionDown
	case DirectionUp, DirectionDown, DirectionLeft, DirectionRight:
		return d
	}
	return DirectionStop
}
