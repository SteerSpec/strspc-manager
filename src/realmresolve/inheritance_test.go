package realmresolve

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/inherit"
	"github.com/SteerSpec/strspc-manager/src/remote"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// diagsFor returns the diagnostics with code whose message mentions substr.
func diagsFor(res *result.Result, code, substr string) []result.Diagnostic {
	var out []result.Diagnostic
	for _, d := range res.Diagnostics {
		if d.Code == code && strings.Contains(d.Message, substr) {
			out = append(out, d)
		}
	}
	return out
}

func TestResolveInheritance_TransitiveChain(t *testing.T) {
	// dev.x depends on dev.y only; dev.y depends on dev.z. SAV's chain
	// reaches dev.z through dev.y's own dependency, loaded on demand.
	got, res := New().Resolve(context.Background(), loadTestRealm(t, "inherit-chain/x"), absTestdata(t, "inherit-chain/x"))
	if len(res.Diagnostics) != 0 {
		t.Fatalf("expected no diagnostics, got: %v", res.Diagnostics)
	}
	if len(got.Inheritance) != 1 {
		t.Fatalf("expected 1 inheritance chain, got %d", len(got.Inheritance))
	}
	inh := got.Inheritance[0]
	if inh.Entity.RealmID != "dev.x" || inh.Entity.Entity.Entity.ID != "SAV" {
		t.Errorf("entity = %s:%s, want dev.x:SAV", inh.Entity.RealmID, inh.Entity.Entity.Entity.ID)
	}
	var hops []string
	for _, h := range inh.Ancestors {
		hops = append(hops, h.RealmID+":"+h.Entity.Entity.ID)
	}
	if strings.Join(hops, ",") != "dev.y:ACCT,dev.z:BASE" {
		t.Errorf("ancestors = %v, want [dev.y:ACCT dev.z:BASE]", hops)
	}

	// The effective set: BASE-001 replaced by ACCT-001, BASE-002 and BASE-003
	// by SAV-002 and SAV-001, both Published, as a Draft override replaces
	// nothing (RUL-018). No rule of SAV overrides ACCT-001, which is itself an
	// override (RUL-026).
	var ids []string
	for _, r := range inherit.Effective(inh.Entity, inh.Ancestors, nil) {
		ids = append(ids, r.QualifiedID())
	}
	if strings.Join(ids, ",") != "dev.y:ACCT-001,dev.x:SAV-001,dev.x:SAV-002" {
		t.Errorf("effective = %v", ids)
	}
}

func TestResolveInheritance_Errors(t *testing.T) {
	_, res := New().Resolve(context.Background(), loadTestRealm(t, "inherit-errors/root"), absTestdata(t, "inherit-errors/root"))

	tests := []struct {
		code, substr string
		sev          result.Severity
	}{
		{"RR014", "entity CYCA: inheritance chain", result.Error},
		{"RR014", "entity CYCB: inheritance chain", result.Error},
		{"RR014", "entity LONGA: inheritance chain", result.Error},
		{"RR013", `entity UNQ: inherits "LIBENT" cannot be resolved: no entity LIBENT in realm dev.root; it exists in dependency dev.lib`, result.Error},
		{"RR013", "realm dev.other is not a dependency of realm dev.root", result.Error},
		{"RR013", "no entity NOPE in realm dev.lib", result.Error},
		{"RR016", `rule OVR-001 overrides "dev.lib:LIBENT-002"`, result.Warning},
		{"RR015", `rule OVR-002 overrides "dev.lib:LIBENT-009": dev.lib:LIBENT-009 is not a rule of any inherited entity`, result.Error},
		{"RR015", "rule NOINH-001", result.Error},
		// A bare target names a rule of the Realm tree; LIBENT-001 is in the
		// dependency dev.lib, so it must be qualified (RUL-043). OVR-005,
		// Retired, is not checked.
		{"RR031", `rule OVR-004 overrides "LIBENT-001": dev.lib:LIBENT-001 is outside the Realm tree of dev.root, so the target must be written "dev.lib:LIBENT-001" (RUL-043)`, result.Error},
		// LIBKID, in the dependency, already overrides the target (RUL-040).
		{"RR027", `rule REPL-002 overrides "dev.lib:LIBENT-001": dev.lib:LIBENT-001 is already replaced by dev.lib:LIBKID-001 in LIBKID`, result.Warning},
		// LIBKID-001, in the dependency, is itself an override (RUL-026).
		{"RR029", `rule REPL-003 overrides "dev.lib:LIBKID-001": dev.lib:LIBKID-001 in LIBKID itself overrides "LIBENT-001"`, result.Error},
		{"RR013", "entity GONEA (through dev.lib:GONEKID)", result.Error},
		{"RR013", "entity GONEB (through dev.lib:GONEKID)", result.Error},
		// A sub-realm qualifier under the declared but missing dev.gone
		// reports the failed dependency, not a missing declaration.
		{"RR013", `entity GONESUB: inherits "dev.gone.auth:X" cannot be resolved: dependency dev.gone of realm dev.root could not be resolved`, result.Error},
		// dev.gone is missing; the root and dev.lib both declare it, and it
		// is loaded once for the root and both chains.
		{"RR002", `dependency "dev.gone"`, result.Error},
	}
	for _, tt := range tests {
		got := diagsFor(res, tt.code, tt.substr)
		if len(got) != 1 {
			t.Errorf("%s %q: got %d matches; diagnostics: %v", tt.code, tt.substr, len(got), res.Diagnostics)
			continue
		}
		if got[0].Severity != tt.sev {
			t.Errorf("%s %q: severity %s, want %s", tt.code, tt.substr, got[0].Severity, tt.sev)
		}
	}
	// LONGB is exactly three hops from LONGE; OVR-003's target is inherited;
	// SUPER-001 is Retired, so its dangling override is not checked; REPL-001
	// is Draft, so its target, already replaced by LIBKID-001, is not
	// reported (RUL-040).
	for _, ok := range []string{"rule OVR-003", "rule OVR-005", "entity LONGB:", "rule SUPER-001", "rule REPL-001"} {
		for _, d := range res.Diagnostics {
			if strings.HasPrefix(d.Message, ok) {
				t.Errorf("unexpected diagnostic for %s: %s", ok, d)
			}
		}
	}
	// Exactly the expected set: 3 RR014, 6 RR013, 2 RR015, 1 RR016, 1 RR027, 1 RR029, 1 RR031, 1 RR002.
	counts := map[string]int{}
	for _, d := range res.Diagnostics {
		counts[d.Code]++
	}
	if counts["RR013"] != 6 || counts["RR014"] != 3 || counts["RR015"] != 2 || counts["RR016"] != 1 || counts["RR027"] != 1 || counts["RR029"] != 1 || counts["RR031"] != 1 || counts["RR002"] != 1 || len(res.Diagnostics) != 16 {
		t.Errorf("diagnostic counts = %v", counts)
	}
}

// TestResolveInheritance_OverrideLiveness checks that RR015, RR016 and RR028
// cover every overriding rule that is not Abandoned, Retired or Terminated, a
// superseded one included (RUL-037), and spare a Retired one. A Published or
// Implemented override of a Draft rule fails (RUL-028); a Draft one, or one of
// a Retired rule, is reported without failing.
func TestResolveInheritance_OverrideLiveness(t *testing.T) {
	_, res := New().Resolve(context.Background(), loadTestRealm(t, "inherit-liveness"), absTestdata(t, "inherit-liveness"))

	for _, tt := range []struct {
		code, substr string
		sev          result.Severity
	}{
		{"RR015", `rule KID-001 overrides "BASE-009"`, result.Error},
		{"RR028", `rule KID-004 overrides "BASE-002": dev.l:BASE-002 is in state "D" in BASE, and a Published or Implemented rule cannot override a Draft rule (RUL-028)`, result.Error},
		{"RR028", `rule KID-007 overrides "BASE-002"`, result.Error},
		{"RR016", `rule KID-008 overrides "BASE-003": dev.l:BASE-003 is in state "R" in BASE`, result.Warning},
		{"RR016", `rule KID-010 overrides "BASE-002": dev.l:BASE-002 is in state "D" in BASE`, result.Warning},
	} {
		got := diagsFor(res, tt.code, tt.substr)
		if len(got) != 1 {
			t.Errorf("%s %q: got %d matches; diagnostics: %v", tt.code, tt.substr, len(got), res.Diagnostics)
			continue
		}
		if got[0].Severity != tt.sev {
			t.Errorf("%s %q: severity %s, want %s", tt.code, tt.substr, got[0].Severity, tt.sev)
		}
	}
	for _, d := range res.Diagnostics {
		if strings.HasPrefix(d.Message, "rule KID-003") || strings.HasPrefix(d.Message, "rule KID-006") {
			t.Errorf("unexpected diagnostic for a Retired rule: %s", d)
		}
	}
	if len(res.Diagnostics) != 5 {
		t.Errorf("expected 5 diagnostics, got: %v", res.Diagnostics)
	}
}

// TestResolveInheritance_TargetAlreadyReplaced checks RUL-040/02: B overrides
// A's rule, so a Published or Implemented rule of C, which inherits B, that
// names the same rule replaces nothing and is reported without failing (RR027),
// a superseded one included. A Draft one is not reported. The message names
// the replacing rules of B in order.
func TestResolveInheritance_TargetAlreadyReplaced(t *testing.T) {
	_, res := New().Resolve(context.Background(), loadTestRealm(t, "inherit-replaced"), absTestdata(t, "inherit-replaced"))

	want := []string{
		`rule C-001 overrides "A-001": dev.o:A-001 is already replaced by dev.o:B-001 in B, so this override replaces nothing (RUL-040)`,
		`rule C-003 overrides "A-001": dev.o:A-001 is already replaced by dev.o:B-001 in B, so this override replaces nothing (RUL-040)`,
		`rule C-005 overrides "A-002": dev.o:A-002 is already replaced by dev.o:B-002 in B, dev.o:B-003 in B, so this override replaces nothing (RUL-040)`,
	}
	var got []string
	for _, d := range res.Diagnostics {
		if d.Code != "RR027" || d.Severity != result.Warning {
			t.Errorf("unexpected diagnostic: %s", d)
			continue
		}
		got = append(got, d.Message)
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("RR027 messages:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !res.OK() {
		t.Errorf("an override whose target is already replaced must not fail: %v", res.Diagnostics)
	}
}

// TestResolveInheritance_OverrideOfOverride checks RUL-026: XTOP inherits YMID,
// which inherits ZBASE, and YMID's rules override ZBASE's. Every rule of XTOP
// that is not Abandoned, Retired or Terminated, a Draft and a superseded one
// included, fails when its target declares `overrides` (RR029), whatever the
// target's state, and on top of what the target's state already reports
// (RR016, RR027, RR028). A target that declares no `overrides` passes.
func TestResolveInheritance_OverrideOfOverride(t *testing.T) {
	_, res := New().Resolve(context.Background(), loadTestRealm(t, "inherit-chained"), absTestdata(t, "inherit-chained"))

	const why = `itself overrides %q, and an override cannot name a rule that declares ` + "`overrides`" + ` (RUL-026)`
	want := []struct {
		code, msg string
		sev       result.Severity
	}{
		// WTOP inherits XTOP, whose Published and Implemented overrides
		// already replace YMID-001 (RUL-040).
		{"RR029", `rule WTOP-001 overrides "YMID-001": dev.c:YMID-001 in YMID ` + fmt.Sprintf(why, "ZBASE-001"), result.Error},
		{"RR027", `rule WTOP-001 overrides "YMID-001": dev.c:YMID-001 is already replaced by dev.c:XTOP-002 in XTOP, dev.c:XTOP-003 in XTOP, dev.c:XTOP-010 in XTOP, dev.c:XTOP-011 in XTOP, so this override replaces nothing (RUL-040)`, result.Warning},
		{"RR029", `rule XTOP-001 overrides "YMID-001": dev.c:YMID-001 in YMID ` + fmt.Sprintf(why, "ZBASE-001"), result.Error},
		{"RR029", `rule XTOP-002 overrides "YMID-001": dev.c:YMID-001 in YMID ` + fmt.Sprintf(why, "ZBASE-001"), result.Error},
		{"RR029", `rule XTOP-003 overrides "YMID-001": dev.c:YMID-001 in YMID ` + fmt.Sprintf(why, "ZBASE-001"), result.Error},
		{"RR029", `rule XTOP-008 overrides "YMID-002": dev.c:YMID-002 in YMID ` + fmt.Sprintf(why, "ZBASE-002"), result.Error},
		{"RR028", `rule XTOP-008 overrides "YMID-002": dev.c:YMID-002 is in state "D" in YMID, and a Published or Implemented rule cannot override a Draft rule (RUL-028)`, result.Error},
		{"RR029", `rule XTOP-009 overrides "YMID-003": dev.c:YMID-003 in YMID ` + fmt.Sprintf(why, "ZBASE-002"), result.Error},
		{"RR016", `rule XTOP-009 overrides "YMID-003": dev.c:YMID-003 is in state "R" in YMID, so it is not inherited and the override has no effect`, result.Warning},
		{"RR029", `rule XTOP-010 overrides "dev.c:YMID-001": dev.c:YMID-001 in YMID ` + fmt.Sprintf(why, "ZBASE-001"), result.Error},
		{"RR029", `rule XTOP-011 overrides "YMID-001": dev.c:YMID-001 in YMID ` + fmt.Sprintf(why, "ZBASE-001"), result.Error},
	}
	if len(res.Diagnostics) != len(want) {
		t.Errorf("got %d diagnostics, want %d: %v", len(res.Diagnostics), len(want), res.Diagnostics)
	}
	for i, w := range want {
		if i >= len(res.Diagnostics) {
			break
		}
		d := res.Diagnostics[i]
		if d.Code != w.code || d.Message != w.msg || d.Severity != w.sev {
			t.Errorf("diagnostic %d = %s %s %q\nwant %s %s %q", i, d.Code, d.Severity, d.Message, w.code, w.sev, w.msg)
		}
	}
}

func TestResolveInheritance_SubRealm(t *testing.T) {
	// auth is a sub-realm of dev.s: its entities inherit parent-realm
	// entities by short or qualified reference, and a sub-realm qualifier
	// on an override normalises onto the realm tree.
	got, res := New().Resolve(context.Background(), loadTestRealm(t, "inherit-sub"), absTestdata(t, "inherit-sub"))
	if len(res.Diagnostics) != 0 {
		t.Fatalf("expected no diagnostics, got: %v", res.Diagnostics)
	}
	if len(got.Inheritance) != 2 {
		t.Fatalf("expected 2 chains, got %d", len(got.Inheritance))
	}
	for _, inh := range got.Inheritance {
		if inh.Entity.RealmID != "dev.s" {
			t.Errorf("%s namespace = %s, want dev.s", inh.Entity.Entity.Entity.ID, inh.Entity.RealmID)
		}
	}
}

func TestResolveInheritance_NoOpWithoutInheritance(t *testing.T) {
	got, res := New().Resolve(context.Background(), loadTestRealm(t, "parent"), absTestdata(t, "parent"))
	if !res.OK() || got.Inheritance != nil {
		t.Errorf("expected no inheritance work: %v, %v", got.Inheritance, res.Diagnostics)
	}
}

func TestResolveInheritance_PrefixNamedDependencyAndItsSubRealm(t *testing.T) {
	// dev.bank.core is a dependency of dev.bank, not a sub-realm of it, and
	// dev.bank.core.auth is a sub-realm the dependency's manifest declares.
	got, res := New().Resolve(context.Background(), loadTestRealm(t, "inherit-prefix/bank"), absTestdata(t, "inherit-prefix/bank"))
	if len(res.Diagnostics) != 0 {
		t.Fatalf("expected no diagnostics, got: %v", res.Diagnostics)
	}
	byEntity := map[string]string{}
	for _, inh := range got.Inheritance {
		a := inh.Ancestors[0]
		byEntity[inh.Entity.Entity.Entity.ID] = a.RealmID + ":" + a.Entity.Entity.ID
	}
	if byEntity["ACCT"] != "dev.bank.core:CORE" || byEntity["LOGIN"] != "dev.bank.core:CAUTH" {
		t.Errorf("chains = %v", byEntity)
	}
}

func TestOriginWithin_RepositoryRoot(t *testing.T) {
	o := originWithin(&remote.Ref{Owner: "o", Repo: "r", Ref: "v1"}, "/cache/x", "/cache/x")
	if o == nil || o.Path != "" {
		t.Errorf("origin at the repository root = %+v, want empty path", o)
	}
	o = originWithin(&remote.Ref{Owner: "o", Repo: "r", Ref: "v1", Path: "rules"}, "/cache/x", "/cache/x/core")
	if o == nil || o.Path != "rules/core" {
		t.Errorf("origin of a subdirectory = %+v, want rules/core", o)
	}
	if originWithin(&remote.Ref{Path: "rules"}, "/cache/x", "/cache/y") != nil {
		t.Error("a directory outside the subtree has no origin")
	}
}
