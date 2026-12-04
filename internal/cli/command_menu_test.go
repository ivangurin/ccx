package cli_test

import (
	"testing"

	"github.com/ivangurin/ccx/internal/cli"
	"github.com/ivangurin/ccx/internal/models"
	"github.com/stretchr/testify/require"
)

// menuTestProviders — two profiles: the first with two models, the second
// without any (Keys order = insertion order: "withmodels", "bare"). No
// daemon block: these are pure menu-shape tests, and pinning a port here
// would couple them to the machine-global 4567 (a live daemon's port).
func menuTestProviders() *models.Providers {
	p := &models.Providers{}
	p.Providers.Set("withmodels", &models.Profile{
		Name:     "Has models",
		Protocol: models.ProtocolAnthropic,
		Models: []models.Model{
			{ID: "m-one", Label: "One", Default: true},
			{ID: "m-two"},
		},
	})
	p.Providers.Set("bare", &models.Profile{Name: "No models", Protocol: models.ProtocolAnthropic})

	return p
}

func TestMenuStages_EndsAfterModelLevel(t *testing.T) {
	next := cli.MenuStagesForTest(menuTestProviders(), 0)

	stage, ok := next(nil)
	require.True(t, ok)
	require.Equal(t, "Choose a provider", stage.Header)

	stage, ok = next([]int{0})
	require.True(t, ok)
	require.Equal(t, "Choose a model · withmodels", stage.Header)

	// the chain is complete after provider+model: ok=false lets the session
	// finish instead of pushing a third model menu (the reported bug)
	_, ok = next([]int{0, 1})
	require.False(t, ok, "the chain must end after provider+model")
}

func TestMenuStages_ProviderRowsShowNameOnly(t *testing.T) {
	p := &models.Providers{}
	p.Providers.Set("withmodels", &models.Profile{Name: "Has models", Protocol: models.ProtocolAnthropic})
	p.Providers.Set("bare", &models.Profile{Protocol: models.ProtocolAnthropic})
	p.Providers.Set("spaces", &models.Profile{Name: "  ", Protocol: models.ProtocolAnthropic})
	p.Providers.Set("dup", &models.Profile{Name: "Has models", Protocol: models.ProtocolAnthropic})

	next := cli.MenuStagesForTest(p, 0)
	stage, ok := next(nil)
	require.True(t, ok)

	items := stage.Items
	require.Len(t, items, 4)
	require.Equal(t, "Has models", items[0].Label, "the name rides the row")
	require.Empty(t, items[0].Detail)
	require.Equal(t, "bare", items[1].Label, "empty name → key fallback")
	require.Empty(t, items[1].Detail)
	require.Equal(t, "  ", items[2].Label, "whitespace name is verbatim — no trim, no fallback")
	require.Equal(t, "Has models", items[3].Label, "duplicate names both render — no dedup")
}

func TestMenuStages_ProfileWithoutModelsEndsChain(t *testing.T) {
	next := cli.MenuStagesForTest(menuTestProviders(), 0)

	_, ok := next([]int{1})

	require.False(t, ok, "a profile without models ends the chain — runMenu switches it directly")
}
