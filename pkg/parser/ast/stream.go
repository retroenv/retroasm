package ast

import "reflect"

// ByteOrder identifies the byte order for data and relocations.
type ByteOrder uint8

const (
	ByteOrderUnknown ByteOrder = iota
	ByteOrderLittle
	ByteOrderBig
)

func immutableValue(value reflect.Value) bool {
	if !value.IsValid() {
		return true
	}

	switch value.Kind() {
	case reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128,
		reflect.String:
		return true

	case reflect.Array:
		for index := range value.Len() {
			if !immutableValue(value.Index(index)) {
				return false
			}
		}

		return true

	case reflect.Struct:
		for _, field := range value.Fields() {
			if !immutableValue(field) {
				return false
			}
		}

		return true

	case reflect.Interface:
		return value.IsNil() || immutableValue(value.Elem())
	default:
		return false
	}
}
