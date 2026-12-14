package podman

import (
	"github.com/charlesng35/shellcn/plugins/shared/dockerengine"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func configSchema() plugin.Schema {
	return dockerengine.ConfigSchema()
}
