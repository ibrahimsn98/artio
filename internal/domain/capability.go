package domain

// ResourceKind is a category of manageable resource.
type ResourceKind string

// Known resource kinds.
const (
	KindMarketplace ResourceKind = "marketplace"
	KindPlugin      ResourceKind = "plugin"
	KindSkill       ResourceKind = "skill"
	KindMCP         ResourceKind = "mcp"
)

// Action is an operation on a resource.
type Action string

// Known actions.
const (
	ActList    Action = "list"
	ActView    Action = "view"
	ActAdd     Action = "add"
	ActEdit    Action = "edit"
	ActRemove  Action = "remove"
	ActEnable  Action = "enable"
	ActDisable Action = "disable"
	ActUpdate  Action = "update"
)

// Via states how an action is carried out.
type Via string

// Known mechanisms.
const (
	ViaCLI  Via = "cli"
	ViaFile Via = "file"
)

// Capability describes whether and how a tool supports an action.
type Capability struct {
	Supported bool
	Via       Via
	// Command is a display template, e.g. "claude plugin update {id} --scope user".
	Command string
	// File is a config file that a ViaCLI action edits before it runs
	// Command, for confirm prompts; "" for none.
	File string
}

// Capabilities maps resource kinds and actions to capabilities.
type Capabilities map[ResourceKind]map[Action]Capability

// Get returns the capability, or the zero value when missing.
func (c Capabilities) Get(k ResourceKind, a Action) Capability {
	return c[k][a]
}

// Supports reports whether the action is supported.
func (c Capabilities) Supports(k ResourceKind, a Action) bool {
	return c.Get(k, a).Supported
}
