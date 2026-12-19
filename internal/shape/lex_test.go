package shape

import (
	"reflect"
	"testing"

	"github.com/devenjarvis/docket/internal/model"
)

func TestJSSpecifiers(t *testing.T) {
	src := `
import "./side-effect";
import React, { useState } from 'react';
import type { T } from "./types";
import * as ns from "./ns";
import {
  a,
  b as c,
} from "./multi";
export * from "./all";
export * as named from "./named";
export { x } from "./x";
export type { Y } from "./y";
export { local };
const lazy = await import("./lazy");
const old = require("./old");
obj.require("./not-a-require");
const meta = import.meta.url;
// import { gone } from "./comment";
/* import { gone } from "./block"; */
const s = "import { gone } from './string'";
const re = /from "\.\/regex"/;
const tpl = ` + "`import ${x} from \"./template\"`" + `;
import last from "./last";
`
	want := []string{"./side-effect", "react", "./types", "./ns", "./multi", "./all", "./named", "./x", "./y", "./lazy", "./old", "./last"}
	if got := jsSpecifiers(src); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestJSXTextDoesNotHideLaterImports(t *testing.T) {
	src := "import a from './a';\nconst p = <p>Don't stop</p>;\nconst b = require('./b');\n"
	if got := jsSpecifiers(src); !reflect.DeepEqual(got, []string{"./a", "./b"}) {
		t.Errorf("got %q", got)
	}
}

func TestPyStatements(t *testing.T) {
	src := `"""Module doc: import notreal"""
import os, app.db as db
from . import sibling
from ..pkg.mod import (
    one,
    two as three,
)
from x import *  # import nothing
s = "import fake"
if True: pass; import late
`
	want := []pyImport{
		{names: []string{"os", "app.db"}},
		{from: ".", names: []string{"sibling"}},
		{from: "..pkg.mod", names: []string{"one", "two"}},
		{from: "x"},
		{names: []string{"late"}},
	}
	if got := pyStatements(src); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestGlobMatch(t *testing.T) {
	for _, c := range []struct {
		pat, name string
		want      bool
	}{
		{"src/worker/**", "src/worker/pool.ts", true},
		{"src/worker/**", "src/worker/a/b/pool.ts", true},
		{"src/**/*.ts", "src/pool.ts", true},
		{"**/pool.ts", "src/worker/pool.ts", true},
		{"src/*.ts", "src/worker/pool.ts", false},
		{"./src/b.ts", "src/b.ts", true},
		{"src/b.ts", "src/b.tsx", false},
	} {
		if got := globMatch(c.pat, c.name); got != c.want {
			t.Errorf("globMatch(%q, %q) = %v", c.pat, c.name, got)
		}
	}
}

func TestMajorityLane(t *testing.T) {
	in, logic, stores := model.LaneIn, model.LaneLogic, model.LaneStores
	for _, c := range []struct {
		lanes []string
		want  string
	}{
		{[]string{logic, logic, in}, logic},
		{[]string{logic, in}, in},
		{[]string{logic, stores}, stores},
		{[]string{stores, in}, in},
		{[]string{logic}, logic},
	} {
		if got := majorityLane(c.lanes); got != c.want {
			t.Errorf("majorityLane(%v) = %s, want %s", c.lanes, got, c.want)
		}
	}
}

func TestUsesStore(t *testing.T) {
	for _, c := range []struct {
		lang, pkg string
		want      bool
	}{
		{langGo, "github.com/jackc/pgx/v5", true},
		{langGo, "github.com/jackc/pgxpool", false},
		{langJS, "@aws-sdk/client-sqs", true},
		{langJS, "pg/lib/client", true},
		{langJS, "undici", false},
		{langPy, "google.cloud.storage", true},
		{langPy, "requests", false},
	} {
		if got := usesStore(c.lang, c.pkg); got != c.want {
			t.Errorf("usesStore(%s, %q) = %v", c.lang, c.pkg, got)
		}
	}
}

func TestFoldNamesAFolderApartFromAModuleOfTheSameName(t *testing.T) {
	var boxes []box
	boxes = append(boxes, box{name: "src/x", folder: "src", mods: []string{"src/x"}})
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"} {
		boxes = append(boxes, box{name: "src/x/" + n, folder: "src/x", mods: []string{"src/x/" + n}})
	}
	got := fold(boxes, 0, map[string]bool{"src/x": true})
	if len(got) != 2 || got[0].name != "src/x" || got[1].name != "src/x/" {
		t.Errorf("got %+v", got)
	}
}
