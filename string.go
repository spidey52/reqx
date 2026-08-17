package reqx

import (
	"fmt"
	"strconv"
)

// asString quickly converts common types to a string without heavy reflection.
func asString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		// Fallback for int64, float32, custom types, etc.
		return fmt.Sprint(x)
	}
}
