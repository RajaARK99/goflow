package z

// Limits, in one place so that they can be compared.
const (
	maxIssues       = 100  // that are reported
	maxFound        = 1000 // after so many, unions no longer explain every variant
	maxDepth        = 128  // of nested JSON values
	maxVariants     = 64   // of a union
	maxSchemaDepth  = 200  // stops a Lazy function that builds a new schema on each call
	maxTypeDepth    = 20   // stops at types that contain themselves, such as type T []T
	maxShownPath    = 40   // bytes of the path of a schema that is nested too deeply
	maxPooledBuffer = 64 << 10

	// Nested unions could multiply the work. What is read more than once is
	// limited to rereadFactor times the data plus rereadAllowance, and every
	// attempt counts as at least attemptCost bytes.
	rereadFactor    = 16
	rereadAllowance = 256 << 10
	attemptCost     = 64

	listedNames = 16 // names of an object that are compared one by one; a map is faster for more
	savedMode   = 0o644

	decimal    = 10 // for strconv
	bits64     = 64
	lengthBits = 32 // of the lengths in struct tags
)
