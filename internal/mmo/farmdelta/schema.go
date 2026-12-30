package farmdelta

import (
	"reflect"
	"strings"
	"sync"
)

var fieldsCache sync.Map

// Struct metadata only. Unknown/unexported names never become patch paths.
func schemaFields(t reflect.Type) map[string]reflect.Type {
	if cached, ok := fieldsCache.Load(t); ok {
		return cached.(map[string]reflect.Type)
	}
	fields := make(map[string]reflect.Type, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.PkgPath != "" {
			continue
		}
		tag := strings.Split(f.Tag.Get("json"), ",")[0]
		if tag == "-" {
			continue
		}
		if tag == "" {
			if f.Anonymous && f.Type.Kind() == reflect.Struct {
				for k, v := range schemaFields(f.Type) {
					fields[k] = v
				}
				continue
			}
			tag = f.Name
		}
		fields[tag] = f.Type
	}
	v, _ := fieldsCache.LoadOrStore(t, fields)
	return v.(map[string]reflect.Type)
}
