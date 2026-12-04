package models

// BuildEnvBlockForTest exposes the unexported env-block builder to the
// external test package — its indent-unit detection is wire-visible: a
// mis-detected unit produces an invalid JSON block and the patch rejects it.
func BuildEnvBlockForTest(file []byte, fresh map[string]string) ([]byte, error) {
	return buildEnvBlock(file, fresh)
}
