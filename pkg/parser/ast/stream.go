package ast

// ByteOrder identifies the byte order for data and relocations.
type ByteOrder uint8

const (
	ByteOrderUnknown ByteOrder = iota
	ByteOrderLittle
	ByteOrderBig
)
