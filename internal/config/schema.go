package config

import (
	"reflect"
	"strings"
)

type schemaField struct {
	Key      string
	Leaf     string
	FlagName string
	Usage    string
	Category string
	Default  string
}

func walkSchema(value reflect.Value, prefix, category string, visit func(schemaField)) {
	for field := range value.Type().Fields() {
		name := field.Tag.Get("key")
		if name == "" {
			continue
		}
		key := name
		if prefix != "" {
			key = prefix + "." + name
		}
		fieldCategory := category
		if tagged := field.Tag.Get("category"); tagged != "" {
			fieldCategory = tagged
		}

		fieldValue := value.FieldByIndex(field.Index)
		if field.Type.Kind() == reflect.Struct {
			walkSchema(fieldValue, key, fieldCategory, visit)
			continue
		}
		visit(schemaField{
			Key:      key,
			Leaf:     name,
			FlagName: field.Tag.Get("flag"),
			Usage:    field.Tag.Get("usage"),
			Category: fieldCategory,
			Default:  fieldValue.String(),
		})
	}
}

func (f schemaField) envName() string {
	return "CARBON_" + strings.ToUpper(strings.ReplaceAll(f.Key, ".", "_"))
}
