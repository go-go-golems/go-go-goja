package jsverbs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/dop251/goja"
	noderequire "github.com/dop251/goja_nodejs/require"
	"github.com/go-go-golems/glazed/pkg/cmds"
	"github.com/go-go-golems/glazed/pkg/cmds/runner"
	"github.com/go-go-golems/glazed/pkg/cmds/values"
	"github.com/go-go-golems/glazed/pkg/types"
	"github.com/go-go-golems/go-go-goja/pkg/engine"
	"github.com/go-go-golems/go-go-goja/pkg/jsevents"
	"github.com/stretchr/testify/require"
)

func TestScanDirDiscoversExpectedPaths(t *testing.T) {
	registry := mustRegistry(t)

	paths := []string{}
	for _, verb := range registry.Verbs() {
		paths = append(paths, verb.FullPath())
	}

	require.ElementsMatch(t, []string{
		"advanced numbers add",
		"advanced numbers list-names",
		"advanced numbers multiply",
		"basics banner",
		"basics echo",
		"basics greet",
		"basics list-issues",
		"basics summarize",
		"events event-timeline",
		"events handled-error",
		"events listener-summary",
		"fswatch watch-and-write",
		"meta pkg-demo ping",
		"nested with-helper render",
	}, paths)
}

func TestScanDirIncludeExcludeFilters(t *testing.T) {
	dir := t.TempDir()
	writeFile := func(rel, body string) {
		t.Helper()
		path := filepath.Join(dir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(body), 0o644))
	}
	writeFile("site.js", `function start() { return { ok: true }; }`)
	writeFile("assets/public/bundle.js", `function generated() { return { skip: true }; }`)
	writeFile("dist/app.js", `function built() { return { skip: true }; }`)
	writeFile("notes.txt", `function ignored() {}`)

	registry, err := ScanDir(dir, ScanOptions{
		Extensions:             []string{".js"},
		FailOnErrorDiagnostics: true,
		Include:                []string{"*.js", "**/*.js"},
		Exclude:                []string{"assets/**", "dist/**"},
	})
	require.NoError(t, err)
	require.Len(t, registry.Files, 1)
	require.Equal(t, "site.js", registry.Files[0].RelPath)
}

func TestScanFSIncludeFilters(t *testing.T) {
	registry, err := ScanFS(fstest.MapFS{
		"site.js":                 &fstest.MapFile{Data: []byte(`function start() { return { ok: true }; }`)},
		"assets/public/bundle.js": &fstest.MapFile{Data: []byte(`function generated() { return { skip: true }; }`)},
	}, ".", ScanOptions{
		Extensions:             []string{"js"},
		FailOnErrorDiagnostics: true,
		Include:                []string{"site.js"},
	})
	require.NoError(t, err)
	require.Len(t, registry.Files, 1)
	require.Equal(t, "site.js", registry.Files[0].RelPath)
}

func TestScanRejectsInvalidFilterGlob(t *testing.T) {
	_, err := ScanFS(fstest.MapFS{
		"site.js": &fstest.MapFile{Data: []byte(`function start() { return { ok: true }; }`)},
	}, ".", ScanOptions{
		Extensions:             []string{"js"},
		FailOnErrorDiagnostics: true,
		Exclude:                []string{"assets/["},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid jsverb exclude glob")
}

func TestFixtureCommandsExecute(t *testing.T) {
	registry := mustRegistry(t)
	commandMap := mustCommandMap(t, registry)

	t.Run("greet", func(t *testing.T) {
		rows := runCommand(t, commandMap["basics greet"], map[string]map[string]interface{}{
			"default": {
				"name":    "Manuel",
				"excited": true,
			},
		})
		require.Equal(t, "Hello, Manuel!", rows[0]["greeting"])
	})

	t.Run("echo primitive", func(t *testing.T) {
		rows := runCommand(t, commandMap["basics echo"], map[string]map[string]interface{}{
			"default": {
				"value": "plain-text",
			},
		})
		require.Equal(t, "plain-text", rows[0]["value"])
	})

	t.Run("writer output", func(t *testing.T) {
		text := runWriterCommand(t, commandMap["basics banner"], map[string]map[string]interface{}{
			"default": {
				"name": "Manuel",
			},
		})
		require.Equal(t, "=== Manuel ===\n", text)
	})

	t.Run("list issues uses shared section and context", func(t *testing.T) {
		rows := runCommand(t, commandMap["basics list-issues"], map[string]map[string]interface{}{
			"default": {
				"repo": "go-go-golems/go-go-goja",
			},
			"filters": {
				"state":  "closed",
				"labels": []string{"bug", "docs"},
			},
		})
		require.Equal(t, "go-go-golems/go-go-goja", rows[0]["repo"])
		require.Equal(t, "closed", rows[0]["state"])
		require.EqualValues(t, 2, rows[0]["labelCount"])
		require.Equal(t, "decorated:go-go-golems/go-go-goja", rows[0]["helper"])
		require.Equal(t, filepath.ToSlash(filepath.Join(repoRoot(t), "examples", "jsverbs", "basic")), rows[0]["rootDir"])
	})

	t.Run("summarize bind all", func(t *testing.T) {
		rows := runCommand(t, commandMap["basics summarize"], map[string]map[string]interface{}{
			"default": {
				"owner": "go-go-golems",
				"repo":  "go-go-goja",
			},
		})
		require.Equal(t, "go-go-golems/go-go-goja", rows[0]["joined"])
	})

	t.Run("async multiply", func(t *testing.T) {
		rows := runCommand(t, commandMap["advanced numbers multiply"], map[string]map[string]interface{}{
			"default": {
				"a": 6,
				"b": 7,
			},
		})
		require.EqualValues(t, 42, rows[0]["product"])
	})

	t.Run("rest argument list", func(t *testing.T) {
		rows := runCommand(t, commandMap["advanced numbers list-names"], map[string]map[string]interface{}{
			"default": {
				"names": []string{"alice", "bob", "charlie"},
			},
		})
		require.Len(t, rows, 3)
		require.Equal(t, "alice", rows[0]["name"])
		require.Equal(t, "charlie", rows[2]["name"])
	})

	t.Run("relative require helper", func(t *testing.T) {
		rows := runCommand(t, commandMap["nested with-helper render"], map[string]map[string]interface{}{
			"default": {
				"prefix": "repo",
				"target": "glazed",
			},
		})
		require.Equal(t, "repo:glazed", rows[0]["value"])
	})

	t.Run("event emitter timeline", func(t *testing.T) {
		rows := runCommand(t, commandMap["events event-timeline"], map[string]map[string]interface{}{
			"default": {
				"prefix": "evt",
				"count":  2,
			},
		})
		require.Len(t, rows, 3)
		require.Equal(t, "once", rows[0]["kind"])
		require.Equal(t, "evt:0", rows[0]["value"])
		require.Equal(t, "tick", rows[1]["kind"])
		require.Equal(t, "evt:0", rows[1]["value"])
		require.Equal(t, "tick", rows[2]["kind"])
		require.Equal(t, "evt:1", rows[2]["value"])
	})

	t.Run("package metadata auto expose", func(t *testing.T) {
		rows := runCommand(t, commandMap["meta pkg-demo ping"], nil)
		require.Equal(t, true, rows[0]["ok"])
	})
}

func TestScanSourcesSupportsRawJS(t *testing.T) {
	registry, err := ScanSources([]SourceFile{
		{
			Path: "inline.js",
			Source: []byte(`
function ping(name) {
  return { greeting: "hi " + name };
}

__verb__("ping", {
  fields: {
    name: { argument: true }
  }
});
`),
		},
	})
	require.NoError(t, err)

	commandMap := mustCommandMap(t, registry)
	rows := runCommand(t, commandMap["inline ping"], map[string]map[string]interface{}{
		"default": {
			"name": "manuel",
		},
	})
	require.Equal(t, "hi manuel", rows[0]["greeting"])
}

func TestScanFSSupportsVirtualFiles(t *testing.T) {
	registry, err := ScanFS(fstest.MapFS{
		"nested/entry.js": {
			Data: []byte(`
function render(prefix, target) {
  const helper = require("./sub/helper");
  return { value: helper.decorate(prefix, target) };
}

__verb__("render", {
  fields: {
    prefix: { argument: true },
    target: { argument: true }
  }
});
`),
		},
		"nested/sub/helper.js": {
			Data: []byte(`exports.decorate = (prefix, target) => prefix + ":" + target;`),
		},
	}, ".", ScanOptions{
		Extensions:             []string{".js"},
		FailOnErrorDiagnostics: true,
	})
	require.NoError(t, err)

	commandMap := mustCommandMap(t, registry)
	rows := runCommand(t, commandMap["nested entry render"], map[string]map[string]interface{}{
		"default": {
			"prefix": "repo",
			"target": "glazed",
		},
	})
	require.Equal(t, "repo:glazed", rows[0]["value"])
}

func TestScanDiagnosticsSurfaceInvalidMetadata(t *testing.T) {
	registry, err := ScanSource("broken.js", `
function greet() {
  return { ok: true };
}

__verb__("greet", {
  short: helper()
});
`)
	require.Error(t, err)
	require.NotNil(t, registry)
	require.Contains(t, err.Error(), "unsupported metadata literal")
	require.Len(t, registry.ErrorDiagnostics(), 1)
	require.Contains(t, registry.ErrorDiagnostics()[0].Message, "invalid __verb__ metadata")
}

func TestObjectFromFileFieldLoadsJSONIntoJSObject(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(configPath, []byte(`{"name":"demo","nested":{"value":42},"items":["a","b","c"]}`), 0o644))

	registry, err := ScanSource("objectfile.js", `
function inspectConfig(config) {
  return [{
    type: typeof config,
    name: config && config.name,
    nested: config && config.nested && config.nested.value,
    listLength: config && config.items && config.items.length
  }];
}

__verb__("inspectConfig", {
  short: "Inspect JSON object loaded from a file",
  fields: {
    config: {
      type: "objectFromFile",
      help: "Path to JSON config file"
    }
  }
});
`)
	require.NoError(t, err)
	commandMap := mustCommandMap(t, registry)
	rows := runCommand(t, commandMap["objectfile inspect-config"], map[string]map[string]interface{}{
		"default": {
			"config": configPath,
		},
	})
	require.Equal(t, "object", rows[0]["type"])
	require.Equal(t, "demo", rows[0]["name"])
	require.EqualValues(t, 42, rows[0]["nested"])
	require.EqualValues(t, 3, rows[0]["listLength"])
}

func TestCommandsFailForUnknownBoundSection(t *testing.T) {
	registry, err := ScanSource("broken.js", `
function summarize(filters) {
  return { ok: !!filters };
}

__verb__("summarize", {
  fields: {
    filters: { bind: "missing" }
  }
});
`)
	require.NoError(t, err)

	_, err = registry.Commands()
	require.Error(t, err)
	require.Contains(t, err.Error(), `unknown section "missing"`)
}

func TestCommandsFailForObjectParamWithoutBind(t *testing.T) {
	registry, err := ScanSource("broken.js", `
function summarize({ owner }) {
  return { owner };
}

__verb__("summarize", {});
`)
	require.NoError(t, err)

	_, err = registry.Commands()
	require.Error(t, err)
	require.Contains(t, err.Error(), "requires a bind")
}

func TestAddSharedSectionRejectsDuplicateSlug(t *testing.T) {
	registry := &Registry{}

	err := registry.AddSharedSection(&SectionSpec{
		Slug:  "filters",
		Title: "Filters",
		Fields: map[string]*FieldSpec{
			"state": {Type: "string"},
		},
	})
	require.NoError(t, err)

	err = registry.AddSharedSection(&SectionSpec{
		Slug:  "filters",
		Title: "Other Filters",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), `duplicate shared section "filters"`)
}

func TestAddSharedSectionRejectsNilFieldSpec(t *testing.T) {
	registry := &Registry{}

	err := registry.AddSharedSection(&SectionSpec{
		Slug:  "filters",
		Title: "Filters",
		Fields: map[string]*FieldSpec{
			"state": nil,
		},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), `shared section "filters" field "state" is nil`)
}

func TestResolveSectionPrefersLocalSectionOverSharedSection(t *testing.T) {
	registry, err := ScanSource("example.js", `
__section__("filters", {
  title: "Local Filters",
  fields: {
    state: { type: "string", default: "closed" }
  }
});

function summarize(filters) {
  return { ok: !!filters };
}

__verb__("summarize", {
  fields: {
    filters: { bind: "filters" }
  }
});
`)
	require.NoError(t, err)
	require.NoError(t, registry.AddSharedSection(&SectionSpec{
		Slug:  "filters",
		Title: "Shared Filters",
		Fields: map[string]*FieldSpec{
			"state": {Type: "string", Default: "open"},
		},
	}))

	verb, ok := registry.Verb("example summarize")
	require.True(t, ok)

	section, ok := registry.ResolveSection(verb, "filters")
	require.True(t, ok)
	require.Equal(t, "Local Filters", section.Title)
	require.Equal(t, "closed", section.Fields["state"].Default)
}

func TestCommandsUseRegistrySharedSection(t *testing.T) {
	registry, err := ScanSource("shared.js", `
function summarize(filters) {
  return {
    state: filters.state,
    labelCount: filters.labels.length
  };
}

__verb__("summarize", {
  fields: {
    filters: { bind: "filters" }
  }
});
`)
	require.NoError(t, err)
	require.NoError(t, registry.AddSharedSection(&SectionSpec{
		Slug:  "filters",
		Title: "Filters",
		Fields: map[string]*FieldSpec{
			"state": {
				Type:    "choice",
				Choices: []string{"open", "closed"},
			},
			"labels": {
				Type: "stringList",
			},
		},
	}))

	commandMap := mustCommandMap(t, registry)
	rows := runCommand(t, commandMap["shared summarize"], map[string]map[string]interface{}{
		"filters": {
			"state":  "closed",
			"labels": []string{"bug", "docs"},
		},
	})
	require.Equal(t, "closed", rows[0]["state"])
	require.EqualValues(t, 2, rows[0]["labelCount"])
}

func TestLocalSectionOverridesRegistrySharedSectionDuringCommandExecution(t *testing.T) {
	registry, err := ScanSource("local.js", `
__section__("filters", {
  fields: {
    localOnly: { type: "string" }
  }
});

function summarize(filters) {
  return {
    local: filters.localOnly,
    shared: filters.sharedOnly
  };
}

__verb__("summarize", {
  fields: {
    filters: { bind: "filters" }
  }
});
`)
	require.NoError(t, err)
	require.NoError(t, registry.AddSharedSection(&SectionSpec{
		Slug:  "filters",
		Title: "Shared Filters",
		Fields: map[string]*FieldSpec{
			"sharedOnly": {Type: "string"},
		},
	}))

	commandMap := mustCommandMap(t, registry)
	rows := runCommand(t, commandMap["local summarize"], map[string]map[string]interface{}{
		"filters": {
			"local-only": "from-local",
		},
	})
	require.Equal(t, "from-local", rows[0]["local"])
	require.Nil(t, rows[0]["shared"])
}

func TestSharedSectionsWorkWithScanFS(t *testing.T) {
	registry, err := ScanFS(fstest.MapFS{
		"nested/entry.js": {
			Data: []byte(`
function render(filters) {
  const helper = require("./sub/helper");
  return { state: filters.state, decorated: helper.decorate(filters.state) };
}

__verb__("render", {
  fields: {
    filters: { bind: "filters" }
  }
});
`),
		},
		"nested/sub/helper.js": {
			Data: []byte(`exports.decorate = (value) => "decorated:" + value;`),
		},
	}, ".", ScanOptions{
		Extensions:             []string{".js"},
		FailOnErrorDiagnostics: true,
	})
	require.NoError(t, err)
	require.NoError(t, registry.AddSharedSection(&SectionSpec{
		Slug:  "filters",
		Title: "Filters",
		Fields: map[string]*FieldSpec{
			"state": {Type: "string"},
		},
	}))

	commandMap := mustCommandMap(t, registry)
	rows := runCommand(t, commandMap["nested entry render"], map[string]map[string]interface{}{
		"filters": {
			"state": "closed",
		},
	})
	require.Equal(t, "closed", rows[0]["state"])
	require.Equal(t, "decorated:closed", rows[0]["decorated"])
}

func TestCommandDescriptionForVerb(t *testing.T) {
	registry := mustRegistry(t)
	verb, ok := registry.Verb("basics greet")
	require.True(t, ok)
	desc, err := registry.CommandDescriptionForVerb(verb)
	require.NoError(t, err)
	require.Equal(t, "greet", desc.Name)
	require.NotNil(t, desc.Schema)
}

func TestTopLevelFieldNamesUseKebabCaseCLI(t *testing.T) {
	registry, err := ScanSource("naming.js", `
function show(profilePath, foo_bar) {
  return [{ profilePath, foo_bar }];
}

__verb__("show", {
  fields: {
    profilePath: { help: "Profile path" },
    foo_bar: { help: "Foo bar" }
  }
});
`)
	require.NoError(t, err)
	verb, ok := registry.Verb("naming show")
	require.True(t, ok)
	desc, err := registry.CommandDescriptionForVerb(verb)
	require.NoError(t, err)
	flags := desc.GetDefaultFlags()
	require.NotNil(t, flags)
	_, ok = flags.Get("profile-path")
	require.True(t, ok, "camelCase field should be exposed as kebab-case CLI flag")
	_, ok = flags.Get("foo-bar")
	require.True(t, ok, "snake_case field should be exposed as kebab-case CLI flag")
	_, ok = flags.Get("profilePath")
	require.False(t, ok, "camelCase field should not be exposed literally")
	_, ok = flags.Get("foo_bar")
	require.False(t, ok, "snake_case field should not be exposed literally")

	commandMap := mustCommandMap(t, registry)
	rows := runCommand(t, commandMap["naming show"], map[string]map[string]interface{}{
		"default": {
			"profile-path": "profiles.yaml",
			"foo-bar":      "snake",
		},
	})
	require.Equal(t, "profiles.yaml", rows[0]["profilePath"])
	require.Equal(t, "snake", rows[0]["foo_bar"])
}

func TestBoundSectionFieldNamesPreserveJavaScriptObjectKeys(t *testing.T) {
	registry, err := ScanSource("section_keys.js", `
__section__("filters", {
  title: "Filters"
});

function summarize(filters) {
  return [{
    local: filters.localOnly,
    hasKebabKey: Object.prototype.hasOwnProperty.call(filters, "local-only")
  }];
}

__verb__("summarize", {
  fields: {
    filters: { bind: "filters" },
    localOnly: { section: "filters", help: "Local-only section field" }
  }
});
`)
	require.NoError(t, err)

	verb, ok := registry.Verb("section-keys summarize")
	require.True(t, ok)
	desc, err := registry.CommandDescriptionForVerb(verb)
	require.NoError(t, err)
	section, ok := desc.GetSection("filters")
	require.True(t, ok)
	fields := section.GetDefinitions()
	_, ok = fields.Get("local-only")
	require.True(t, ok, "section field should be exposed as kebab-case CLI/config key")
	_, ok = fields.Get("localOnly")
	require.False(t, ok, "section field should not be exposed literally at the CLI boundary")

	commandMap := mustCommandMap(t, registry)
	rows := runCommand(t, commandMap["section-keys summarize"], map[string]map[string]interface{}{
		"filters": {
			"local-only": "from-section",
		},
	})
	require.Equal(t, "from-section", rows[0]["local"])
	require.Equal(t, false, rows[0]["hasKebabKey"])
}

func TestSharedSectionFieldNamesUseKebabCaseCLIAndCamelCaseObjectKeys(t *testing.T) {
	registry, err := ScanSource("shared_section_keys.js", `
function summarize(filters) {
  return [{
    max: filters.maxResults,
    hasKebabKey: Object.prototype.hasOwnProperty.call(filters, "max-results")
  }];
}

__verb__("summarize", {
  fields: {
    filters: { bind: "filters" }
  }
});
`)
	require.NoError(t, err)
	require.NoError(t, registry.AddSharedSection(&SectionSpec{
		Slug:  "filters",
		Title: "Filters",
		Fields: map[string]*FieldSpec{
			"maxResults": {Type: "int"},
		},
	}))

	verb, ok := registry.Verb("shared-section-keys summarize")
	require.True(t, ok)
	desc, err := registry.CommandDescriptionForVerb(verb)
	require.NoError(t, err)
	section, ok := desc.GetSection("filters")
	require.True(t, ok)
	fields := section.GetDefinitions()
	_, ok = fields.Get("max-results")
	require.True(t, ok)
	_, ok = fields.Get("maxResults")
	require.False(t, ok)

	commandMap := mustCommandMap(t, registry)
	rows := runCommand(t, commandMap["shared-section-keys summarize"], map[string]map[string]interface{}{
		"filters": {
			"max-results": 10,
		},
	})
	require.EqualValues(t, 10, rows[0]["max"])
	require.Equal(t, false, rows[0]["hasKebabKey"])
}

func TestBindAllAndContextUseJavaScriptFieldNames(t *testing.T) {
	registry, err := ScanSource("all_context_keys.js", `
__section__("filters", {
  fields: {
    maxResults: { type: "int" }
  }
});

function inspect(allValues, meta) {
  return [{
    defaultProfile: allValues.profilePath,
    defaultHasKebabKey: Object.prototype.hasOwnProperty.call(allValues, "profile-path"),
    filterMax: allValues.maxResults,
    filterHasKebabKey: Object.prototype.hasOwnProperty.call(allValues, "max-results"),
    contextMax: meta.sections.filters.maxResults,
    rawContextMax: meta.rawValues.filters["max-results"]
  }];
}

__verb__("inspect", {
  sections: ["filters"],
  fields: {
    allValues: { bind: "all" },
    meta: { bind: "context" },
    profilePath: { help: "Profile path" }
  }
});
`)
	require.NoError(t, err)

	commandMap := mustCommandMap(t, registry)
	rows := runCommand(t, commandMap["all-context-keys inspect"], map[string]map[string]interface{}{
		"default": {
			"profile-path": "profiles.yaml",
		},
		"filters": {
			"max-results": 42,
		},
	})
	require.Equal(t, "profiles.yaml", rows[0]["defaultProfile"])
	require.Equal(t, false, rows[0]["defaultHasKebabKey"])
	require.EqualValues(t, 42, rows[0]["filterMax"])
	require.Equal(t, false, rows[0]["filterHasKebabKey"])
	require.EqualValues(t, 42, rows[0]["contextMax"])
	require.EqualValues(t, 42, rows[0]["rawContextMax"])
}

func TestCommandForVerbWithInvokerUsesCustomInvoker(t *testing.T) {
	registry := mustRegistry(t)
	verb, ok := registry.Verb("basics greet")
	require.True(t, ok)

	called := false
	cmd, err := registry.CommandForVerbWithInvoker(verb, func(ctx context.Context, gotRegistry *Registry, gotVerb *VerbSpec, parsedValues *values.Values) (interface{}, error) {
		called = true
		require.Equal(t, registry, gotRegistry)
		require.Equal(t, verb, gotVerb)
		require.NotNil(t, parsedValues)
		return map[string]interface{}{
			"greeting": "custom:" + gotVerb.FullPath(),
		}, nil
	})
	require.NoError(t, err)

	rows := runCommand(t, cmd, map[string]map[string]interface{}{
		"default": {
			"name": "Manuel",
		},
	})
	require.True(t, called)
	require.Equal(t, "custom:basics greet", rows[0]["greeting"])
}

func TestCommandsWithInvokerUsesCustomInvokerForWriterCommands(t *testing.T) {
	registry := mustRegistry(t)
	commandMap := mustCommandMapWithInvoker(t, registry, func(ctx context.Context, gotRegistry *Registry, gotVerb *VerbSpec, parsedValues *values.Values) (interface{}, error) {
		require.Equal(t, registry, gotRegistry)
		require.NotNil(t, gotVerb)
		require.NotNil(t, parsedValues)
		return fmt.Sprintf("custom writer for %s\n", gotVerb.FullPath()), nil
	})

	text := runWriterCommand(t, commandMap["basics banner"], map[string]map[string]interface{}{
		"default": {
			"name": "Manuel",
		},
	})
	require.Equal(t, "custom writer for basics banner\n", text)
}

func TestCommandsWithInvokerNilFallsBackToDefaultExecution(t *testing.T) {
	registry := mustRegistry(t)
	commandMap := mustCommandMapWithInvoker(t, registry, nil)

	rows := runCommand(t, commandMap["basics greet"], map[string]map[string]interface{}{
		"default": {
			"name":    "Manuel",
			"excited": true,
		},
	})
	require.Equal(t, "Hello, Manuel!", rows[0]["greeting"])
}

func TestInvokeInRuntimeReusesLiveRuntime(t *testing.T) {
	registry := mustRegistry(t)
	verb, ok := registry.Verb("basics list-issues")
	require.True(t, ok)

	requireOpt, err := engine.RequireOptionWithModuleRootsFromScript(
		filepath.Join(repoRoot(t), "examples", "jsverbs", "basic", "basics.js"),
		engine.DefaultModuleRootsOptions(),
	)
	require.NoError(t, err)

	builder := engine.NewRuntimeFactoryBuilder().
		WithRequireOptions(noderequire.WithLoader(registry.RequireLoader())).
		UseModuleMiddleware(engine.MiddlewareOnly("fs", "events"))
	if requireOpt != nil {
		builder = builder.WithRequireOptions(requireOpt)
	}
	factory, err := builder.Build()
	require.NoError(t, err)
	rt, err := factory.NewRuntime(engine.WithStartupContext(context.Background()), engine.WithLifetimeContext(context.Background()))
	require.NoError(t, err)
	defer func() { _ = rt.Close(context.Background()) }()

	desc, err := registry.CommandDescriptionForVerb(verb)
	require.NoError(t, err)
	cmd := &Command{CommandDescription: desc, registry: registry, verb: verb}
	parsedValues, err := runner.ParseCommandValues(cmd, runner.WithValuesForSections(map[string]map[string]interface{}{
		"default": {
			"repo": "go-go-golems/go-go-goja",
		},
		"filters": {
			"state":  "closed",
			"labels": []string{"bug", "docs"},
		},
	}))
	require.NoError(t, err)

	result, err := registry.InvokeInRuntime(context.Background(), rt, verb, parsedValues)
	require.NoError(t, err)
	rows, err := rowsFromResult(result)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	row := rowToMap(rows[0])
	require.Equal(t, "go-go-golems/go-go-goja", row["repo"])
	require.Equal(t, "closed", row["state"])
	require.EqualValues(t, 2, row["labelCount"])

	stillAlive, err := rt.Owner.Call(context.Background(), "test.still-alive", func(_ context.Context, vm *goja.Runtime) (any, error) {
		return vm.RunString(`(() => 42)()`)
	})
	require.NoError(t, err)
	value, ok := stillAlive.(goja.Value)
	require.True(t, ok)
	require.EqualValues(t, 42, value.ToInteger())
}

func TestFSWatchJsverbUsesInstalledHelper(t *testing.T) {
	registry := mustRegistry(t)
	verb, ok := registry.Verb("fswatch watch-and-write")
	require.True(t, ok)

	dir := t.TempDir()
	requireOpt, err := engine.RequireOptionWithModuleRootsFromScript(
		filepath.Join(repoRoot(t), "examples", "jsverbs", "basic", "fswatch.js"),
		engine.DefaultModuleRootsOptions(),
	)
	require.NoError(t, err)

	builder := engine.NewRuntimeFactoryBuilder().
		WithRequireOptions(noderequire.WithLoader(registry.RequireLoader())).
		UseModuleMiddleware(engine.MiddlewareOnly("fs", "events")).
		WithRuntimeInitializers(
			jsevents.Install(),
			jsevents.FSWatchHelper(jsevents.FSWatchOptions{
				Root:           dir,
				AllowRecursive: true,
				MaxDebounce:    time.Second,
			}),
		)
	if requireOpt != nil {
		builder = builder.WithRequireOptions(requireOpt)
	}
	factory, err := builder.Build()
	require.NoError(t, err)
	rt, err := factory.NewRuntime(engine.WithStartupContext(context.Background()), engine.WithLifetimeContext(context.Background()))
	require.NoError(t, err)
	defer func() { _ = rt.Close(context.Background()) }()

	desc, err := registry.CommandDescriptionForVerb(verb)
	require.NoError(t, err)
	cmd := &Command{CommandDescription: desc, registry: registry, verb: verb}
	parsedValues, err := runner.ParseCommandValues(cmd, runner.WithValuesForSections(map[string]map[string]interface{}{
		"default": {
			"dir":         dir,
			"file-name":   "nested/from-jsverb.txt",
			"recursive":   true,
			"debounce-ms": 25,
			"include":     []string{"**/*.txt"},
			"exclude":     []string{"**/ignored/**"},
		},
	}))
	require.NoError(t, err)

	result, err := registry.InvokeInRuntime(context.Background(), rt, verb, parsedValues)
	require.NoError(t, err)
	rows, err := rowsFromResult(result)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	row := rowToMap(rows[0])
	require.Equal(t, "fsnotify", row["source"])
	require.Equal(t, dir, row["watchPath"])
	require.Contains(t, row["name"], "from-jsverb.txt")
	require.Equal(t, "nested/from-jsverb.txt", row["relativeName"])
	require.NotEmpty(t, row["op"])
	require.Equal(t, true, row["recursive"])
	require.Equal(t, true, row["connectionRecursive"])
	require.EqualValues(t, 25, row["connectionDebounceMs"])
	require.Equal(t, true, row["debounced"])
	require.Equal(t, true, row["closeResult"])
	require.GreaterOrEqual(t, row["count"], int64(1))
}

func TestUnknownSectionStillFailsWhenAbsentFromBothCatalogs(t *testing.T) {
	registry, err := ScanSource("broken.js", `
function summarize(filters) {
  return { ok: !!filters };
}

__verb__("summarize", {
  fields: {
    filters: { bind: "missing" }
  }
});
`)
	require.NoError(t, err)
	require.NoError(t, registry.AddSharedSection(&SectionSpec{
		Slug:  "filters",
		Title: "Filters",
		Fields: map[string]*FieldSpec{
			"state": {Type: "string"},
		},
	}))

	_, err = registry.Commands()
	require.Error(t, err)
	require.Contains(t, err.Error(), `unknown section "missing"`)
}

func mustRegistry(t *testing.T) *Registry {
	t.Helper()
	registry, err := ScanDir(filepath.Join(repoRoot(t), "examples", "jsverbs", "basic"))
	require.NoError(t, err)
	return registry
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)
	return root
}

func mustCommandMap(t *testing.T, registry *Registry) map[string]cmds.Command {
	t.Helper()
	return mustCommandMapWithInvoker(t, registry, nil)
}

func mustCommandMapWithInvoker(t *testing.T, registry *Registry, invoker VerbInvoker) map[string]cmds.Command {
	t.Helper()
	commands, err := registry.CommandsWithInvoker(invoker)
	require.NoError(t, err)
	ret := map[string]cmds.Command{}
	for i, command := range commands {
		ret[registry.Verbs()[i].FullPath()] = command
	}
	return ret
}

func runCommand(t *testing.T, command cmds.Command, valuesBySection map[string]map[string]interface{}) []map[string]interface{} {
	t.Helper()
	parsedValues, err := runner.ParseCommandValues(command, runner.WithValuesForSections(valuesBySection))
	require.NoError(t, err)

	glazeCommand, ok := command.(cmds.GlazeCommand)
	require.True(t, ok)

	gp := &captureProcessor{}
	err = glazeCommand.RunIntoGlazeProcessor(context.Background(), parsedValues, gp)
	require.NoError(t, err)
	err = gp.Close(context.Background())
	require.NoError(t, err)

	rows := make([]map[string]interface{}, 0, len(gp.rows))
	for _, row := range gp.rows {
		rows = append(rows, rowToMap(row))
	}
	return rows
}

func runWriterCommand(t *testing.T, command cmds.Command, valuesBySection map[string]map[string]interface{}) string {
	t.Helper()
	parsedValues, err := runner.ParseCommandValues(command, runner.WithValuesForSections(valuesBySection))
	require.NoError(t, err)

	writerCommand, ok := command.(cmds.WriterCommand)
	require.True(t, ok)

	var b strings.Builder
	err = writerCommand.RunIntoWriter(context.Background(), parsedValues, &b)
	require.NoError(t, err)
	return b.String()
}

func rowToMap(row types.Row) map[string]interface{} {
	ret := map[string]interface{}{}
	for pair := row.Oldest(); pair != nil; pair = pair.Next() {
		ret[pair.Key] = pair.Value
	}
	return ret
}

type captureProcessor struct {
	rows []types.Row
}

func (c *captureProcessor) AddRow(_ context.Context, row types.Row) error {
	c.rows = append(c.rows, row)
	return nil
}

func (c *captureProcessor) Close(context.Context) error {
	return nil
}

// stringArray maps to glazed's TypeStringArray ("stringArray", glazed v1.5.0):
// one item per occurrence, never split at commas. Its default is a string list.
func TestStringArrayFieldType(t *testing.T) {
	ft, err := glazedFieldType(&FieldSpec{Type: "stringArray"})
	require.NoError(t, err)
	require.Equal(t, "stringArray", string(ft))
	def, err := normalizeDefaultValue([]interface{}{"fast, then slow", "done"}, ft)
	require.NoError(t, err)
	require.Equal(t, []string{"fast, then slow", "done"}, def)
}
