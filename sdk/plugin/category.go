package plugin

type Category string

const (
	CategoryShell          Category = "shell"
	CategoryFiles          Category = "files"
	CategoryContainers     Category = "containers"
	CategoryVirtualization Category = "virtualization"
	CategoryRemoteDesktop  Category = "remote_desktop"
	CategoryDatabases      Category = "databases"
	CategoryOrchestration  Category = "orchestration"
	CategoryCloud          Category = "cloud"
	CategoryNetwork        Category = "network"
	CategorySecurity       Category = "security"
	CategoryDevOps         Category = "devops"
	CategoryObservability  Category = "observability"
	CategorySearch         Category = "search"
	CategoryMessaging      Category = "messaging"
	CategoryOther          Category = "other"
)

type CategoryInfo struct {
	Key   Category `json:"key"`
	Label string   `json:"label"`
	Icon  Icon     `json:"icon"`
	Order int      `json:"order"`
}

var builtInPluginCategories = []CategoryInfo{
	{Key: CategoryShell, Label: "Shell & terminal", Icon: Lucide("terminal"), Order: 10},
	{Key: CategoryFiles, Label: "Files & storage", Icon: Lucide("folder-open"), Order: 20},
	{Key: CategoryContainers, Label: "Containers", Icon: Lucide("boxes"), Order: 30},
	{Key: CategoryVirtualization, Label: "Virtualization", Icon: Lucide("server"), Order: 40},
	{Key: CategoryRemoteDesktop, Label: "Remote desktop", Icon: Lucide("monitor"), Order: 50},
	{Key: CategoryDatabases, Label: "Databases", Icon: Lucide("database"), Order: 60},
	{Key: CategoryOrchestration, Label: "Orchestration", Icon: Lucide("ship-wheel"), Order: 70},
	{Key: CategoryCloud, Label: "Cloud", Icon: Lucide("cloud"), Order: 80},
	{Key: CategoryNetwork, Label: "Network", Icon: Lucide("network"), Order: 90},
	{Key: CategorySecurity, Label: "Security", Icon: Lucide("shield"), Order: 100},
	{Key: CategoryDevOps, Label: "DevOps & CI", Icon: Lucide("git-branch"), Order: 110},
	{Key: CategoryObservability, Label: "Observability", Icon: Lucide("activity"), Order: 120},
	{Key: CategorySearch, Label: "Search", Icon: Lucide("search"), Order: 130},
	{Key: CategoryMessaging, Label: "Messaging", Icon: Lucide("messages-square"), Order: 140},
	{Key: CategoryOther, Label: "Other", Icon: Lucide("plug"), Order: 1000},
}

var builtInCategoryByKey = func() map[Category]CategoryInfo {
	out := make(map[Category]CategoryInfo, len(builtInPluginCategories))
	for _, info := range builtInPluginCategories {
		out[info.Key] = info
	}
	return out
}()

func CategoryLookup(category Category) (CategoryInfo, bool) {
	info, ok := builtInCategoryByKey[category]
	return info, ok
}

func pluginCategoryInfo(category Category) CategoryInfo {
	if info, ok := CategoryLookup(category); ok {
		return info
	}
	return builtInCategoryByKey[CategoryOther]
}
