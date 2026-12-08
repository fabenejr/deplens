package javascript

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestScan(t *testing.T) {
	tests := []struct {
		name string
		lang Lang
		src  string
		want []Import
	}{
		{
			name: "default and named with alias",
			lang: LangTypeScript,
			src:  `import React, { useState as useS, useEffect } from 'react';`,
			want: []Import{{Specifier: "react", Package: "react", Kind: KindESM, Symbols: []string{"default", "useState", "useEffect"}, Line: 1}},
		},
		{
			name: "namespace import",
			lang: LangJavaScript,
			src:  `import * as _ from "lodash";`,
			want: []Import{{Specifier: "lodash", Package: "lodash", Kind: KindESM, Symbols: []string{"*"}, Line: 1}},
		},
		{
			name: "side-effect import of subpath",
			lang: LangJavaScript,
			src:  `import "@fontsource/inter/400.css";`,
			want: []Import{{Specifier: "@fontsource/inter/400.css", Package: "@fontsource/inter", Kind: KindESM, Line: 1}},
		},
		{
			name: "import type",
			lang: LangTypeScript,
			src:  `import type { ZodSchema } from 'zod';`,
			want: []Import{{Specifier: "zod", Package: "zod", Kind: KindESM, Symbols: []string{"ZodSchema"}, TypeOnly: true, Line: 1}},
		},
		{
			name: "inline type specifiers only",
			lang: LangTypeScript,
			src:  `import { type A, type B } from 'x';`,
			want: []Import{{Specifier: "x", Package: "x", Kind: KindESM, Symbols: []string{"A", "B"}, TypeOnly: true, Line: 1}},
		},
		{
			name: "mixed inline type and value",
			lang: LangTypeScript,
			src:  `import { type A, b } from 'x';`,
			want: []Import{{Specifier: "x", Package: "x", Kind: KindESM, Symbols: []string{"A", "b"}, Line: 1}},
		},
		{
			name: "re-exports",
			lang: LangTypeScript,
			src: `export { format, parseISO as parse } from 'date-fns';
export * from '@scope/utils';
export * as icons from 'lucide-react';
export const local = 1;`,
			want: []Import{
				{Specifier: "date-fns", Package: "date-fns", Kind: KindReexport, Symbols: []string{"format", "parseISO"}, Line: 1},
				{Specifier: "@scope/utils", Package: "@scope/utils", Kind: KindReexport, Symbols: []string{"*"}, Line: 2},
				{Specifier: "lucide-react", Package: "lucide-react", Kind: KindReexport, Symbols: []string{"*"}, Line: 3},
			},
		},
		{
			name: "commonjs require variants",
			lang: LangJavaScript,
			src: `const express = require('express');
const { join, resolve: r, ...rest } = require('path');
const { merge, pick } = require('lodash');
const debounce = require('lodash').debounce;`,
			want: []Import{
				{Specifier: "express", Package: "express", Kind: KindCJS, Symbols: []string{"*"}, Line: 1},
				{Specifier: "path", Kind: KindCJS, Symbols: []string{"*"}, Line: 2},
				{Specifier: "lodash", Package: "lodash", Kind: KindCJS, Symbols: []string{"merge", "pick"}, Line: 3},
				{Specifier: "lodash", Package: "lodash", Kind: KindCJS, Symbols: []string{"debounce"}, Line: 4},
			},
		},
		{
			name: "typescript import-equals-require",
			lang: LangTypeScript,
			src:  `import fs = require("fs-extra");`,
			want: []Import{{Specifier: "fs-extra", Package: "fs-extra", Kind: KindCJS, Symbols: []string{"*"}, Line: 1}},
		},
		{
			name: "dynamic import, static and computed",
			lang: LangJavaScript,
			src: `const m = await import('chart.js');
const n = await import(` + "`./locale/${lang}.js`" + `);`,
			want: []Import{{Specifier: "chart.js", Package: "chart.js", Kind: KindDynamic, Symbols: []string{"*"}, Line: 1}},
		},
		{
			name: "tsx component",
			lang: LangTSX,
			src: `import { Button } from '@/components/ui/button';
import { clsx } from 'clsx';
export function App() { return <Button className={clsx('a')}>hi</Button>; }`,
			want: []Import{
				// "@/..." is a tsconfig path alias, not an npm scope.
				{Specifier: "@/components/ui/button", Kind: KindESM, Symbols: []string{"Button"}, Line: 1},
				{Specifier: "clsx", Package: "clsx", Kind: KindESM, Symbols: []string{"clsx"}, Line: 2},
			},
		},
		{
			name: "relative and node builtin",
			lang: LangTypeScript,
			src: `import { a } from './a';
import { readFile } from 'node:fs/promises';`,
			want: []Import{
				{Specifier: "./a", Kind: KindESM, Symbols: []string{"a"}, Line: 1},
				{Specifier: "node:fs/promises", Kind: KindESM, Symbols: []string{"readFile"}, Line: 2},
			},
		},
	}

	s := New()
	defer s.Close()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := s.Scan(tt.lang, []byte(tt.src))
			if err != nil {
				t.Fatalf("Scan: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Scan mismatch\n got: %+v\nwant: %+v", got, tt.want)
			}
		})
	}
}

func TestPackageName(t *testing.T) {
	tests := map[string]string{
		"react":            "react",
		"lodash/merge":     "lodash",
		"@scope/pkg":       "@scope/pkg",
		"@scope/pkg/a/b":   "@scope/pkg",
		"./x":              "",
		"../x":             "",
		"/abs":             "",
		"#internal":        "",
		"node:fs":          "",
		"fs":               "",
		"fs/promises":      "",
		"https://esm.sh/x": "",
		"@scope":           "",
		"~/lib/x":          "",
		"$lib/x":           "",
		"@/x":              "",
		"0xpkg":            "0xpkg",
		"JSONStream":       "JSONStream",
		"":                 "",
	}
	for in, want := range tests {
		got, ok := PackageName(in)
		if got != want || ok != (want != "") {
			t.Errorf("PackageName(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

func TestLangFor(t *testing.T) {
	cases := map[string]Lang{"a.js": LangJavaScript, "a.CJS": LangJavaScript, "a.ts": LangTypeScript, "a.d.ts": LangTypeScript, "a.tsx": LangTSX}
	for path, want := range cases {
		got, err := LangFor(path)
		if err != nil || got != want {
			t.Errorf("LangFor(%q) = %v, %v; want %v", path, got, err, want)
		}
	}
	if _, err := LangFor("a.css"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("LangFor(a.css) err = %v; want ErrUnsupported", err)
	}
}

func TestScanDir(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/index.ts", `import { z } from 'zod';`)
	write("src/no-imports.ts", `export const x = 1;`)
	write("node_modules/zod/index.js", `require('should-be-skipped');`)
	write("README.md", `import x from 'not-code';`)
	write(".claude/worktrees/feature/.git", "gitdir: /elsewhere")
	write(".claude/worktrees/feature/src/index.ts", `import 'nested-worktree';`)
	write(".gitignore", "# generated\n*.gen.ts\n/tmp/\n!keep.gen.ts\n")
	write("src/schema.gen.ts", `import 'ignored-by-glob';`)
	write("src/keep.gen.ts", `import 'kept-by-negation';`)
	write("tmp/scratch.ts", `import 'ignored-anchored-dir';`)
	write("pkg/tmp/real.ts", `import 'not-anchored-here';`)
	write("pkg/.gitignore", "legacy/\n")
	write("pkg/legacy/old.js", `require('ignored-by-nested-gitignore');`)
	write("legacy/root.js", `require('nested-rule-does-not-apply');`)

	got, err := ScanDir(root, Options{Workers: 3})
	if err != nil {
		t.Fatalf("ScanDir: %v", err)
	}
	imp := func(spec string, kind Kind, symbols ...string) []Import {
		return []Import{{Specifier: spec, Package: spec, Kind: kind, Symbols: symbols, Line: 1}}
	}
	want := []FileResult{
		{Path: "legacy/root.js", Imports: imp("nested-rule-does-not-apply", KindCJS, SymbolNamespace)},
		{Path: "pkg/tmp/real.ts", Imports: imp("not-anchored-here", KindESM)},
		{Path: "src/index.ts", Imports: imp("zod", KindESM, "z")},
		{Path: "src/keep.gen.ts", Imports: imp("kept-by-negation", KindESM)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ScanDir mismatch\n got: %+v\nwant: %+v", got, want)
	}
}

func TestScanDirRejectsFiles(t *testing.T) {
	f := filepath.Join(t.TempDir(), "a.ts")
	if err := os.WriteFile(f, []byte("export {}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ScanDir(f, Options{}); !errors.Is(err, ErrNotDir) {
		t.Errorf("err = %v; want ErrNotDir", err)
	}
	if _, err := ScanDir(filepath.Join(f, "missing"), Options{}); err == nil {
		t.Error("missing dir: want an error")
	}
}
