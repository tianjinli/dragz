package auditlog

import (
	"fmt"
	"regexp"
	"sort"
	"sync/atomic"
)

// Code is a stable machine identifier written to sys_operation_log.module or
// .action. Modules use dotted domain.resource names; actions are lowercase
// underscored verbs.
var codePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)?$`)

// Contribution is one plugin's declarative addition to the operation-log
// catalogue. Core codes cannot be redefined by a plugin; plugin codes must be
// unique across plugins so a stored row always resolves to one label.
type Contribution struct {
	Modules []Entry
	Actions []Entry
}

// Catalog is an immutable snapshot of the core catalogue plus all compiled-in
// plugin contributions. All read/write validation in the process consults the
// active snapshot, so a plugin can introduce its own module/action without a
// core code change or a new database CHECK migration.
type Catalog struct {
	modules []Entry
	actions []Entry

	moduleZH map[string]string
	moduleEN map[string]string
	actionZH map[string]string
	actionEN map[string]string
}

var active atomic.Pointer[Catalog]

func init() {
	active.Store(&Catalog{
		modules:  append([]Entry(nil), moduleCatalog...),
		actions:  append([]Entry(nil), actionCatalog...),
		moduleZH: indexLabels(moduleCatalog, func(e Entry) string { return e.ZH }),
		moduleEN: indexLabels(moduleCatalog, func(e Entry) string { return e.EN }),
		actionZH: indexLabels(actionCatalog, func(e Entry) string { return e.ZH }),
		actionEN: indexLabels(actionCatalog, func(e Entry) string { return e.EN }),
	})
}

// Default returns the active process-wide catalogue.
func Default() *Catalog { return active.Load() }

// SetContributions replaces the plugin contribution set atomically. It is
// called once kernel.Build succeeds, so a failed build never installs a broken
// catalogue. The returned error means the active catalogue is unchanged.
func SetContributions(contribs map[string]Contribution) error {
	catalog, err := BuildCatalog(contribs)
	if err != nil {
		return err
	}
	active.Store(catalog)
	return nil
}

// BuildCatalog merges the core catalogue with plugin contributions and
// validates every contributed code and label.
func BuildCatalog(contribs map[string]Contribution) (*Catalog, error) {
	modules := append([]Entry(nil), moduleCatalog...)
	actions := append([]Entry(nil), actionCatalog...)
	coreModules := make(map[string]struct{}, len(modules))
	coreActions := make(map[string]struct{}, len(actions))
	for _, e := range modules {
		coreModules[e.Code] = struct{}{}
	}
	for _, e := range actions {
		coreActions[e.Code] = struct{}{}
	}

	ids := make([]string, 0, len(contribs))
	for id := range contribs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if !validContributor(id) {
			return nil, fmt.Errorf("audit catalog: invalid plugin id %q", id)
		}
		c := contribs[id]
		for _, e := range c.Modules {
			if err := validateContribution(id, "module", e, coreModules); err != nil {
				return nil, err
			}
			coreModules[e.Code] = struct{}{}
			modules = append(modules, e)
		}
		for _, e := range c.Actions {
			if err := validateContribution(id, "action", e, coreActions); err != nil {
				return nil, err
			}
			coreActions[e.Code] = struct{}{}
			actions = append(actions, e)
		}
	}
	sortEntries(modules)
	sortEntries(actions)
	return &Catalog{
		modules:  modules,
		actions:  actions,
		moduleZH: indexLabels(modules, func(e Entry) string { return e.ZH }),
		moduleEN: indexLabels(modules, func(e Entry) string { return e.EN }),
		actionZH: indexLabels(actions, func(e Entry) string { return e.ZH }),
		actionEN: indexLabels(actions, func(e Entry) string { return e.EN }),
	}, nil
}

func validContributor(id string) bool {
	if len(id) < 3 || len(id) > 16 || id[0] < 'a' || id[0] > 'z' {
		return false
	}
	for i := 1; i < len(id); i++ {
		c := id[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

func validateContribution(pluginID, kind string, e Entry, taken map[string]struct{}) error {
	if !codePattern.MatchString(e.Code) {
		return fmt.Errorf("audit catalog: plugin %q %s code %q must be lowercase dotted/underscored", pluginID, kind, e.Code)
	}
	if e.ZH == "" || e.EN == "" {
		return fmt.Errorf("audit catalog: plugin %q %s %q needs both ZH and EN labels", pluginID, kind, e.Code)
	}
	if _, exists := taken[e.Code]; exists {
		return fmt.Errorf("audit catalog: plugin %q %s code %q already declared", pluginID, kind, e.Code)
	}
	return nil
}

func sortEntries(entries []Entry) {
	sort.Slice(entries, func(i, j int) bool { return entries[i].Code < entries[j].Code })
}

func (c *Catalog) Modules() []Entry          { return append([]Entry(nil), c.modules...) }
func (c *Catalog) Actions() []Entry          { return append([]Entry(nil), c.actions...) }
func (c *Catalog) ValidModule(m string) bool { _, ok := c.moduleZH[m]; return ok }
func (c *Catalog) ValidAction(a string) bool { _, ok := c.actionZH[a]; return ok }

func (c *Catalog) ModuleCodes() []string {
	codes := make([]string, 0, len(c.modules))
	for _, e := range c.modules {
		codes = append(codes, e.Code)
	}
	return codes
}

func (c *Catalog) ActionCodes() []string {
	codes := make([]string, 0, len(c.actions))
	for _, e := range c.actions {
		codes = append(codes, e.Code)
	}
	return codes
}

func (c *Catalog) ModuleLabel(module, lang string) string {
	if lang == "zh" {
		if label, ok := c.moduleZH[module]; ok {
			return label
		}
		return module
	}
	if label, ok := c.moduleEN[module]; ok {
		return label
	}
	return module
}

func (c *Catalog) ActionLabel(action, lang string) string {
	if lang == "zh" {
		if label, ok := c.actionZH[action]; ok {
			return label
		}
		return action
	}
	if label, ok := c.actionEN[action]; ok {
		return label
	}
	return action
}
