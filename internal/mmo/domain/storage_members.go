package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	r "cozyfarm.local/golang/internal/world/river"
)

// ValidateV12MemberNames rejects aliases of known JSON struct members and
// noncanonical numeric map keys. Go's decoder otherwise accepts alternate
// case spellings and may apply two members to one field in source order.
// This is a storage migration guard, not an import normalizer. Callers must
// independently validate exact decoded-key uniqueness and domain semantics.
// Unknown members are not interpreted as struct fields; the lossless codec
// must either preserve them or reject the conversion.
func ValidateV12MemberNames(raw []byte) error {
	if len(raw) == 0 || len(raw) > MaxSnapshotBytes {
		return ErrSnapshot
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return ErrSnapshot
	}
	return validateStructMembers(m, reflect.TypeFor[r.State](), 0, false)
}

// ValidateV12AuxMembers checks the V12 nonspatial member map. The caller must
// separately prove Fields and Objects lossless against their typed encoding;
// skipping those values here does not allow a differently cased world key.
func ValidateV12AuxMembers(m map[string]json.RawMessage) error {
	return validateStructMembers(m, reflect.TypeFor[r.State](), 0, true)
}

func validateMemberNames(raw []byte, typ reflect.Type, depth int) error {
	if depth > 256 {
		return ErrSnapshot
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil
	}
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	switch typ.Kind() {
	case reflect.Struct:
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil || m == nil {
			return ErrSnapshot
		}
		return validateStructMembers(m, typ, depth, false)
	case reflect.Map:
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil || m == nil {
			return ErrSnapshot
		}
		for k, v := range m {
			key := typ.Key()
			switch key.Kind() {
			case reflect.String:
				// String keys identify data; case-sensitive keys are valid.
			case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
				i, err := strconv.ParseInt(k, 10, key.Bits())
				if err != nil || strconv.FormatInt(i, 10) != k {
					return ErrSnapshot
				}
			case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
				i, err := strconv.ParseUint(k, 10, key.Bits())
				if err != nil || strconv.FormatUint(i, 10) != k {
					return ErrSnapshot
				}
			default:
				// A new map key encoding must receive an explicit witness.
				return ErrSnapshot
			}
			if err := validateMemberNames(v, typ.Elem(), depth+1); err != nil {
				return err
			}
		}
	case reflect.Array, reflect.Slice:
		// V12 custom scalar/slice decoders (seedPocket/quickSlots) retain
		// their separate domain validation. No struct alias exists in a
		// primitive array. A []byte encoding is a JSON string.
		if typ.Elem().Kind() == reflect.Uint8 && typ.Kind() == reflect.Slice {
			return nil
		}
		var a []json.RawMessage
		if err := json.Unmarshal(raw, &a); err != nil {
			return ErrSnapshot
		}
		for _, v := range a {
			if err := validateMemberNames(v, typ.Elem(), depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateStructMembers(m map[string]json.RawMessage, typ reflect.Type, depth int, skipWorld bool) error {
	if m == nil {
		return ErrSnapshot
	}
	fields := make(map[string]reflect.Type, typ.NumField())
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if f.PkgPath != "" {
			continue
		}
		name := strings.Split(f.Tag.Get("json"), ",")[0]
		if name == "-" {
			continue
		}
		// V12 uses named exported fields, not anonymous flattened fields.
		// Fail closed if a new embedded representation is introduced.
		if f.Anonymous && name == "" {
			return fmt.Errorf("%w: unsupported embedded member in %s", ErrSnapshot, typ)
		}
		if name == "" {
			name = f.Name
		}
		fields[name] = f.Type
	}
	for k, v := range m {
		ft, ok := fields[k]
		if !ok {
			for name := range fields {
				if strings.EqualFold(name, k) {
					return fmt.Errorf("%w: noncanonical member %q in %s", ErrSnapshot, k, typ)
				}
			}
			continue
		}
		if skipWorld && (k == "Fields" || k == "Objects") {
			continue
		}
		if err := validateMemberNames(v, ft, depth+1); err != nil {
			return err
		}
	}
	return nil
}
