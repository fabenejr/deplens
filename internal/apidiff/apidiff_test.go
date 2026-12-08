package apidiff

import (
	"strings"
	"testing"
)

var v1 = map[string]string{
	"package.json": `{"name":"lib","exports":{".":{"import":{"types":"./dist/index.d.mts"},"require":"./dist/index.cjs"}}}`,
	"dist/index.d.mts": `/** Creates a client. */
export declare function createClient(opts: ClientOptions): Client;
export declare function createClient(url: string): Client;
export interface ClientOptions {
  /** base URL */
  url: string;
  retries?: number;
  timeout: number;
}
export * from './util.mjs';
export { Thing as Renamed } from './thing';
import { Internal } from './internal';
export { Internal };
declare const helper: (x: number) => string;
export { helper };
export type Mode = 'a' | 'b';
export declare enum Level { Low = 0, High = 1 }
export declare class Client {
  constructor(opts: ClientOptions);
  get(path: string): Promise<unknown>;
  static version: string;
}
export default createClient;
export * as ns from './ns';
export { x } from 'other-package';
`,
	"dist/util.d.mts":    "export declare function slugify(s: string): string;\nexport declare const VERSION: string;\n",
	"dist/thing.d.ts":    "export interface Thing { id: string }",
	"dist/internal.d.ts": "export declare class Internal { run(): void }",
	"dist/ns/index.d.ts": "export declare function a(): void;",
}

var v2 = map[string]string{
	"package.json": `{"name":"lib","types":"./dist/index.d.ts"}`,
	"dist/index.d.ts": `
// reformatted, comments changed: no difference
export declare function createClient(opts: ClientOptions): Client;
export interface ClientOptions {
  url: string;
  retries?: number;
  timeout: number | string;
  signal?: AbortSignal;
}
export * from './util';
export { Thing as Renamed } from './thing';
export type Mode = 'a' | 'b' | 'c';
export declare enum Level { Low = 0, High = 1 }
export declare class Client {
  constructor(opts: ClientOptions);
  get(path: string, init?: RequestInit): Promise<unknown>;
}
export default createClient;
export declare function brandNew(): void;
`,
	"dist/util.d.ts":  "export declare function slugify(s: string): string;\n",
	"dist/thing.d.ts": "export interface Thing {\n  id: string\n}",
}

func TestExtract(t *testing.T) {
	api := Extract("lib", v1)
	if api.Unsupported != "" || api.Entry != "dist/index.d.mts" {
		t.Fatalf("entry %q, unsupported %q", api.Entry, api.Unsupported)
	}
	if !api.Partial {
		t.Error("a re-export from another package must mark the API partial")
	}
	want := "Client ClientOptions Internal Level Mode Renamed VERSION createClient default helper ns slugify"
	if got := strings.Join(sortedKeys(api.Symbols), " "); got != want {
		t.Fatalf("exports:\n got %s\nwant %s", got, want)
	}
	cc := api.Symbols["createClient"]
	if cc.Kind != KindFunction || !strings.Contains(cc.Sig, "function createClient(opts: ClientOptions): Client; function createClient(url: string): Client") {
		t.Errorf("overloads: %+v", cc)
	}
	if api.Symbols["default"].Sig != cc.Sig {
		t.Errorf("default export = %+v", api.Symbols["default"])
	}
	opts := api.Symbols["ClientOptions"]
	if opts.Sig != "interface ClientOptions" || opts.Members["url"] != "url: string" || len(opts.Members) != 3 {
		t.Errorf("interface: %+v", opts)
	}
	if c := api.Symbols["Client"]; c.Members["static version"] != "static version: string" || c.Members["constructor"] == "" {
		t.Errorf("class members: %+v", c.Members)
	}
	if h := api.Symbols["helper"]; h.Kind != KindVariable || h.Sig != "const helper: (x: number) => string" {
		t.Errorf("local re-export: %+v", h)
	}
	if ns := api.Symbols["ns"]; ns.Kind != KindNamespace || ns.Members["a"] == "" {
		t.Errorf("namespace re-export: %+v", ns)
	}
	if r := api.Symbols["Renamed"]; r.Kind != KindInterface {
		t.Errorf("renamed re-export: %+v", r)
	}
}

func TestCompareFiltersToUsedSymbols(t *testing.T) {
	before, after := Extract("lib", v1), Extract("lib", v2)

	all := Compare(before, after, nil)
	if !all.AllSymbols || all.Removed != 4 || all.Added != 1 {
		t.Fatalf("totals: removed %d, added %d, all %v; changes %+v", all.Removed, all.Added, all.AllSymbols, all.Changes)
	}
	// Formatting and comment changes do not count.
	for _, c := range all.Changes {
		if c.Symbol == "Renamed" || c.Symbol == "slugify" || c.Symbol == "Level" {
			t.Errorf("%s reported as %s", c.Symbol, c.Change)
		}
	}

	d := Compare(before, after, []string{"createClient"})
	got := map[string]Change{}
	for _, c := range d.Changes {
		got[c.Symbol] = c
	}
	if len(got) != 3 {
		t.Fatalf("changes: %+v", d.Changes)
	}
	if c := got["createClient"]; c.Change != Changed || c.Via != "" || !strings.Contains(c.Before, "url: string") {
		t.Errorf("createClient: %+v", c)
	}
	opts := got["ClientOptions"]
	if opts.Via != "createClient" || len(opts.AddedMembers) != 1 || len(opts.ChangedMembers) != 1 || opts.After != "" {
		t.Errorf("ClientOptions: %+v", opts)
	}
	if !strings.Contains(opts.ChangedMembers[0], "timeout: number → timeout: number | string") {
		t.Errorf("changed member: %q", opts.ChangedMembers)
	}
	if c := got["Client"]; c.Via != "createClient" || len(c.RemovedMembers) != 1 || len(c.ChangedMembers) != 1 {
		t.Errorf("Client: %+v", c)
	}
	if d.Changes[0].Symbol != "createClient" {
		t.Errorf("direct uses come first: %s", d.Changes[0].Symbol)
	}
	if _, ok := got["Mode"]; ok {
		t.Error("Mode is not used")
	}

	d = Compare(before, after, []string{"VERSION", "Mode"})
	if len(d.Changes) != 2 || d.Changes[0].Change != Removed || d.Changes[0].Symbol != "VERSION" {
		t.Errorf("removed first: %+v", d.Changes)
	}
	if d := Compare(before, after, []string{"*"}); !d.AllSymbols || len(d.Changes) != len(all.Changes) {
		t.Errorf("namespace import keeps everything: %d vs %d", len(d.Changes), len(all.Changes))
	}
}

func TestUnsupported(t *testing.T) {
	noTypes := Extract("x", map[string]string{"package.json": `{"main":"index.js"}`})
	if noTypes.Unsupported == "" {
		t.Error("package without declarations")
	}
	eq := Extract("x", map[string]string{"package.json": `{}`, "index.d.ts": "declare function f(): void;\nexport = f;"})
	if eq.Unsupported == "" || len(eq.Symbols) != 0 {
		t.Errorf("export =: %+v", eq)
	}
	ok := Extract("x", map[string]string{"package.json": `{"main":"lib/main.js"}`, "lib/main.d.ts": "export declare const a: 1;"})
	if ok.Entry != "lib/main.d.ts" || ok.Symbols["a"] == nil {
		t.Errorf("main fallback: %+v", ok)
	}
	if d := Compare(noTypes, ok, nil); d.Unsupported == "" {
		t.Error("Compare must carry the reason")
	}
}

func TestAmbientModuleAndCycles(t *testing.T) {
	api := Extract("legacy", map[string]string{
		"package.json": `{"typings":"types"}`,
		"types/index.d.ts": `declare module "legacy" {
  export function run(): void;
  export interface Opts { a: number }
}
declare module "something-else" { export function nope(): void }`,
	})
	if api.Entry != "types/index.d.ts" || api.Symbols["run"] == nil || api.Symbols["Opts"] == nil || api.Symbols["nope"] != nil {
		t.Errorf("ambient module: %+v", api)
	}

	cyc := Extract("c", map[string]string{
		"package.json": `{}`,
		"index.d.ts":   "export * from './a';\nexport declare const root: 1;",
		"a.d.ts":       "export * from './index';\nexport declare const a: 1;",
	})
	if cyc.Symbols["a"] == nil || cyc.Symbols["root"] == nil {
		t.Errorf("cycle: %v", sortedKeys(cyc.Symbols))
	}
}

func TestRenamedNamespaceMembersKeepTheExportedName(t *testing.T) {
	api := func(decl string) *API {
		return Extract("p", map[string]string{
			"package.json": `{"types":"index.d.ts"}`,
			"index.d.ts":   "import * as z from \"./m\";\nexport { z };\n",
			"m.d.ts":       decl,
		})
	}
	d := Compare(
		api("declare class ZodType {}\nexport { ZodType, ZodType as Schema };\n"),
		api("export interface ZodType { a: string }\nexport type Schema = ZodType;\n"),
		nil,
	)
	if len(d.Changes) != 1 {
		t.Fatalf("changes = %+v", d.Changes)
	}
	got := strings.Join(d.Changes[0].ChangedMembers, "\n")
	if !strings.Contains(got, "Schema: class ZodType") || strings.Contains(got, "ZodType: ") {
		t.Fatalf("changed members = %q", got)
	}
}
