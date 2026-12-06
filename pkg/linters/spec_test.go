//go:build !integration

package linters_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters"
	"github.com/github/gh-aw/pkg/linters/appendbytestring"
	"github.com/github/gh-aw/pkg/linters/appendoneelement"
	"github.com/github/gh-aw/pkg/linters/blankassigncomma"
	"github.com/github/gh-aw/pkg/linters/blankassignedcleanuperror"
	"github.com/github/gh-aw/pkg/linters/bufferresetbeforereuse"
	"github.com/github/gh-aw/pkg/linters/bufioscannererunchecked"
	"github.com/github/gh-aw/pkg/linters/bytesbufferstring"
	"github.com/github/gh-aw/pkg/linters/bytescomparestring"
	"github.com/github/gh-aw/pkg/linters/closeerrorunchecked"
	"github.com/github/gh-aw/pkg/linters/consolestderr"
	"github.com/github/gh-aw/pkg/linters/contextcancelnotdeferred"
	"github.com/github/gh-aw/pkg/linters/ctxbackground"
	"github.com/github/gh-aw/pkg/linters/deferinloop"
	deferrerrorunchecked "github.com/github/gh-aw/pkg/linters/deferred-error-unchecked"
	"github.com/github/gh-aw/pkg/linters/errorfwrapv"
	"github.com/github/gh-aw/pkg/linters/errormessage"
	"github.com/github/gh-aw/pkg/linters/errorsnewerrorstring"
	"github.com/github/gh-aw/pkg/linters/errortypeassertion"
	"github.com/github/gh-aw/pkg/linters/errstringmatch"
	"github.com/github/gh-aw/pkg/linters/excessivefuncparams"
	"github.com/github/gh-aw/pkg/linters/execcommandoutputerrdiscard"
	"github.com/github/gh-aw/pkg/linters/execcommandwithoutcontext"
	"github.com/github/gh-aw/pkg/linters/fileclosenotdeferred"
	"github.com/github/gh-aw/pkg/linters/filepathwalkpreferwalkdir"
	"github.com/github/gh-aw/pkg/linters/fmterrorfnoverbs"
	"github.com/github/gh-aw/pkg/linters/formatintitoa"
	"github.com/github/gh-aw/pkg/linters/fprintferrorunchecked"
	"github.com/github/gh-aw/pkg/linters/fprintlnsprintf"
	"github.com/github/gh-aw/pkg/linters/generatedyamlheredoc"
	"github.com/github/gh-aw/pkg/linters/globwalkignorederror"
	"github.com/github/gh-aw/pkg/linters/goroutinemissingrecover"
	"github.com/github/gh-aw/pkg/linters/goroutineresourceleak"
	"github.com/github/gh-aw/pkg/linters/hardcodedfilepath"
	"github.com/github/gh-aw/pkg/linters/hasprefixdotdotpathescape"
	"github.com/github/gh-aw/pkg/linters/httpclientnotimeout"
	"github.com/github/gh-aw/pkg/linters/httpnoctx"
	"github.com/github/gh-aw/pkg/linters/httprespbodyclose"
	"github.com/github/gh-aw/pkg/linters/httpstatuscode"
	"github.com/github/gh-aw/pkg/linters/ignoredlocalerror"
	"github.com/github/gh-aw/pkg/linters/ioutildeprecated"
	"github.com/github/gh-aw/pkg/linters/jsondecodertrailingdataunchecked"
	"github.com/github/gh-aw/pkg/linters/jsondecoderunknownfields"
	"github.com/github/gh-aw/pkg/linters/jsonmarshalignoredeerror"
	"github.com/github/gh-aw/pkg/linters/jsonunmarshalbytesconversion"
	"github.com/github/gh-aw/pkg/linters/largefunc"
	"github.com/github/gh-aw/pkg/linters/lenstringsplit"
	"github.com/github/gh-aw/pkg/linters/lenstringzero"
	"github.com/github/gh-aw/pkg/linters/logfatallibrary"
	"github.com/github/gh-aw/pkg/linters/manualmutexunlock"
	"github.com/github/gh-aw/pkg/linters/manualpathconcat"
	"github.com/github/gh-aw/pkg/linters/mapclearloop"
	"github.com/github/gh-aw/pkg/linters/mapdeletecheck"
	"github.com/github/gh-aw/pkg/linters/nilctxpassed"
	osstatignoredeerrorderef "github.com/github/gh-aw/pkg/linters/os-stat-ignored-error-deref"
	"github.com/github/gh-aw/pkg/linters/osexitafterdefer"
	"github.com/github/gh-aw/pkg/linters/osexitinlibrary"
	"github.com/github/gh-aw/pkg/linters/osgetenvlibrary"
	"github.com/github/gh-aw/pkg/linters/osisnotexist"
	"github.com/github/gh-aw/pkg/linters/osopenreadallpreferreadfile"
	"github.com/github/gh-aw/pkg/linters/osremoveuncheckedcleanup"
	"github.com/github/gh-aw/pkg/linters/ossetenvlibrary"
	"github.com/github/gh-aw/pkg/linters/packagelevelmutableslicemap"
	panicinlibrarycode "github.com/github/gh-aw/pkg/linters/panic-in-library-code"
	"github.com/github/gh-aw/pkg/linters/prefercutprefix"
	"github.com/github/gh-aw/pkg/linters/rawloginlib"
	"github.com/github/gh-aw/pkg/linters/readerstringconv"
	reflectdeepequalusage "github.com/github/gh-aw/pkg/linters/reflect-deepequal-usage"
	"github.com/github/gh-aw/pkg/linters/regexpcompileinfunction"
	"github.com/github/gh-aw/pkg/linters/regexpdynamicpattern"
	"github.com/github/gh-aw/pkg/linters/regexpmatchstringinfunction"
	"github.com/github/gh-aw/pkg/linters/seenmapbool"
	"github.com/github/gh-aw/pkg/linters/slicemakezerolength"
	"github.com/github/gh-aw/pkg/linters/sortbasicslices"
	"github.com/github/gh-aw/pkg/linters/sortslice"
	"github.com/github/gh-aw/pkg/linters/splitindexzero"
	splitlinesonnewline "github.com/github/gh-aw/pkg/linters/splitlines-on-newline"
	"github.com/github/gh-aw/pkg/linters/sprintfbool"
	"github.com/github/gh-aw/pkg/linters/sprintferrdot"
	"github.com/github/gh-aw/pkg/linters/sprintferrorsnew"
	"github.com/github/gh-aw/pkg/linters/sprintfint"
	"github.com/github/gh-aw/pkg/linters/ssljson"
	"github.com/github/gh-aw/pkg/linters/strconvparseignorederror"
	"github.com/github/gh-aw/pkg/linters/stringbytesroundtrip"
	"github.com/github/gh-aw/pkg/linters/stringreplaceminusone"
	"github.com/github/gh-aw/pkg/linters/stringsconcatloop"
	"github.com/github/gh-aw/pkg/linters/stringscountcontains"
	"github.com/github/gh-aw/pkg/linters/stringsindexcontains"
	"github.com/github/gh-aw/pkg/linters/stringsindexhasprefix"
	"github.com/github/gh-aw/pkg/linters/stringsjoinone"
	"github.com/github/gh-aw/pkg/linters/stringssplitfirst"
	"github.com/github/gh-aw/pkg/linters/timeafterleak"
	"github.com/github/gh-aw/pkg/linters/timenowsub"
	"github.com/github/gh-aw/pkg/linters/timesleepnocontext"
	"github.com/github/gh-aw/pkg/linters/timeurlparseignorederror"
	"github.com/github/gh-aw/pkg/linters/tolowerequalfold"
	"github.com/github/gh-aw/pkg/linters/trimleftright"
	"github.com/github/gh-aw/pkg/linters/trimspacestringbytes"
	"github.com/github/gh-aw/pkg/linters/typeassertionnil"
	"github.com/github/gh-aw/pkg/linters/typeassertionokdiscarded"
	unchecked_deferredclose "github.com/github/gh-aw/pkg/linters/unchecked-deferred-close"
	uncheckedsliceindex "github.com/github/gh-aw/pkg/linters/unchecked-slice-index"
	"github.com/github/gh-aw/pkg/linters/uncheckedflushreturn"
	"github.com/github/gh-aw/pkg/linters/uncheckedtypeassertion"
	walkdirignoredeerror "github.com/github/gh-aw/pkg/linters/walk-dir-ignored-error"
	"github.com/github/gh-aw/pkg/linters/walkfuncerrshadow"
	"github.com/github/gh-aw/pkg/linters/wgdonenotdeferred"
	"github.com/github/gh-aw/pkg/linters/writebytestring"
	"github.com/github/gh-aw/pkg/linters/writefilepublicpermsensitive"
)

// TestSpec tests derive from pkg/linters/README.md. They enforce the documented
// public surface of the linters namespace (the Analyzer entry point exposed by
// each documented subpackage and the documented default thresholds) without
// coupling to analyzer internals.

// docAnalyzer pairs a README "Subpackages" table label with the Analyzer value
// that subpackage is documented to expose.
type docAnalyzer struct {
	label    string
	analyzer *analysis.Analyzer
}

// documentedAnalyzers returns the analyzer subpackages documented in the README
// "Public API > Subpackages" table. The README documents 107 analyzer
// subpackages (the non-analyzer `internal` helper subpackage is excluded because
// it exposes no Analyzer).
//
// Spec (README "Public API > Subpackages"):
//
//	appendbytestring, appendoneelement, blankassigncomma, blankassignedcleanuperror, bufferresetbeforereuse, bufioscannererunchecked, bytesbufferstring, bytescomparestring, closeerrorunchecked, contextcancelnotdeferred, ctxbackground, deferinloop, deferrerrorunchecked, errorfwrapv, excessivefuncparams, errormessage, errorsnewerrorstring, timeurlparseignorederror,
//	errortypeassertion, errstringmatch, execcommandoutputerrdiscard, execcommandwithoutcontext, fileclosenotdeferred, filepathwalkpreferwalkdir, fmterrorfnoverbs, formatintitoa, fprintferrorunchecked, fprintlnsprintf,
//	generatedyamlheredoc, globwalkignorederror, goroutinemissingrecover, goroutineresourceleak, hardcodedfilepath, hasprefixdotdotpathescape, httpclientnotimeout, httpnoctx, httprespbodyclose, httpstatuscode, ignoredlocalerror, ioutildeprecated, jsondecodertrailingdataunchecked, jsondecoderunknownfields, jsonmarshalignoredeerror, jsonunmarshalbytesconversion, largefunc, lenstringsplit, lenstringzero,
//	logfatallibrary, manualmutexunlock, manualpathconcat, mapclearloop, mapdeletecheck, nilctxpassed, osexitafterdefer, osexitinlibrary, osgetenvlibrary, osisnotexist, osopenreadallpreferreadfile, osremoveuncheckedcleanup, osstatignoredeerrorderef, ossetenvlibrary, packagelevelmutableslicemap, panic-in-library-code, prefercutprefix, rawloginlib,
//	readerstringconv, reflectdeepequalusage, regexpcompileinfunction, regexpdynamicpattern, regexpmatchstringinfunction, seenmapbool, slicemakezerolength, sortbasicslices, sortslice, splitindexzero, splitlines-on-newline, sprintferrdot, sprintferrorsnew, sprintfbool, sprintfint, ssljson,
//	strconvparseignorederror, stringbytesroundtrip, stringreplaceminusone, stringsconcatloop, stringscountcontains, stringsindexcontains, stringsindexhasprefix, stringsjoinone, stringssplitfirst,
//	timeafterleak, timesleepnocontext, timenowsub,
//	tolowerequalfold, trimleftright, trimspacestringbytes, typeassertionnil, typeassertionokdiscarded, unchecked_deferredclose, uncheckedflushreturn, uncheckedsliceindex, uncheckedtypeassertion, walkdirignoredeerror, walkfuncerrshadow, wgdonenotdeferred, writebytestring, writefilepublicpermsensitive
func documentedAnalyzers() []docAnalyzer {
	return []docAnalyzer{
		{"appendbytestring", appendbytestring.Analyzer},
		{"appendoneelement", appendoneelement.Analyzer},
		{"blankassigncomma", blankassigncomma.Analyzer},
		{"blankassignedcleanuperror", blankassignedcleanuperror.Analyzer},
		{"bufferresetbeforereuse", bufferresetbeforereuse.Analyzer},
		{"bufioscannererunchecked", bufioscannererunchecked.Analyzer},
		{"bytesbufferstring", bytesbufferstring.Analyzer},
		{"bytescomparestring", bytescomparestring.Analyzer},
		{"closeerrorunchecked", closeerrorunchecked.Analyzer},
		{"consolestderr", consolestderr.Analyzer},
		{"contextcancelnotdeferred", contextcancelnotdeferred.Analyzer},
		{"ctxbackground", ctxbackground.Analyzer},
		{"deferinloop", deferinloop.Analyzer},
		{"deferrerrorunchecked", deferrerrorunchecked.Analyzer},
		{"errorfwrapv", errorfwrapv.Analyzer},
		{"excessivefuncparams", excessivefuncparams.Analyzer},
		{"errormessage", errormessage.Analyzer},
		{"errorsnewerrorstring", errorsnewerrorstring.Analyzer},
		{"timeurlparseignorederror", timeurlparseignorederror.Analyzer},
		{"errortypeassertion", errortypeassertion.Analyzer},
		{"errstringmatch", errstringmatch.Analyzer},
		{"execcommandoutputerrdiscard", execcommandoutputerrdiscard.Analyzer},
		{"execcommandwithoutcontext", execcommandwithoutcontext.Analyzer},
		{"fileclosenotdeferred", fileclosenotdeferred.Analyzer},
		{"filepathwalkpreferwalkdir", filepathwalkpreferwalkdir.Analyzer},
		{"fmterrorfnoverbs", fmterrorfnoverbs.Analyzer},
		{"formatintitoa", formatintitoa.Analyzer},
		{"fprintferrorunchecked", fprintferrorunchecked.Analyzer},
		{"fprintlnsprintf", fprintlnsprintf.Analyzer},
		{"generatedyamlheredoc", generatedyamlheredoc.Analyzer},
		{"globwalkignorederror", globwalkignorederror.Analyzer},
		{"goroutinemissingrecover", goroutinemissingrecover.Analyzer},
		{"goroutineresourceleak", goroutineresourceleak.Analyzer},
		{"hardcodedfilepath", hardcodedfilepath.Analyzer},
		{"hasprefixdotdotpathescape", hasprefixdotdotpathescape.Analyzer},
		{"httpclientnotimeout", httpclientnotimeout.Analyzer},
		{"httpnoctx", httpnoctx.Analyzer},
		{"httprespbodyclose", httprespbodyclose.Analyzer},
		{"httpstatuscode", httpstatuscode.Analyzer},
		{"ignoredlocalerror", ignoredlocalerror.Analyzer},
		{"ioutildeprecated", ioutildeprecated.Analyzer},
		{"jsondecodertrailingdataunchecked", jsondecodertrailingdataunchecked.Analyzer},
		{"jsondecoderunknownfields", jsondecoderunknownfields.Analyzer},
		{"jsonmarshalignoredeerror", jsonmarshalignoredeerror.Analyzer},
		{"jsonunmarshalbytesconversion", jsonunmarshalbytesconversion.Analyzer},
		{"largefunc", largefunc.Analyzer},
		{"lenstringsplit", lenstringsplit.Analyzer},
		{"lenstringzero", lenstringzero.Analyzer},
		{"logfatallibrary", logfatallibrary.Analyzer},
		{"manualmutexunlock", manualmutexunlock.Analyzer},
		{"manualpathconcat", manualpathconcat.Analyzer},
		{"mapclearloop", mapclearloop.Analyzer},
		{"mapdeletecheck", mapdeletecheck.Analyzer},
		{"nilctxpassed", nilctxpassed.Analyzer},
		{"osexitafterdefer", osexitafterdefer.Analyzer},
		{"osexitinlibrary", osexitinlibrary.Analyzer},
		{"osgetenvlibrary", osgetenvlibrary.Analyzer},
		{"osisnotexist", osisnotexist.Analyzer},
		{"osopenreadallpreferreadfile", osopenreadallpreferreadfile.Analyzer},
		{"osremoveuncheckedcleanup", osremoveuncheckedcleanup.Analyzer},
		{"osstatignoredeerrorderef", osstatignoredeerrorderef.Analyzer},
		{"ossetenvlibrary", ossetenvlibrary.Analyzer},
		{"packagelevelmutableslicemap", packagelevelmutableslicemap.Analyzer},
		{"panic-in-library-code", panicinlibrarycode.Analyzer},
		{"prefercutprefix", prefercutprefix.Analyzer},
		{"rawloginlib", rawloginlib.Analyzer},
		{"readerstringconv", readerstringconv.Analyzer},
		{"reflectdeepequalusage", reflectdeepequalusage.Analyzer},
		{"regexpcompileinfunction", regexpcompileinfunction.Analyzer},
		{"regexpdynamicpattern", regexpdynamicpattern.Analyzer},
		{"regexpmatchstringinfunction", regexpmatchstringinfunction.Analyzer},
		{"seenmapbool", seenmapbool.Analyzer},
		{"slicemakezerolength", slicemakezerolength.Analyzer},
		{"sortbasicslices", sortbasicslices.Analyzer},
		{"sortslice", sortslice.Analyzer},
		{"splitindexzero", splitindexzero.Analyzer},
		{"splitlines-on-newline", splitlinesonnewline.Analyzer},
		{"sprintferrdot", sprintferrdot.Analyzer},
		{"sprintferrorsnew", sprintferrorsnew.Analyzer},
		{"sprintfbool", sprintfbool.Analyzer},
		{"sprintfint", sprintfint.Analyzer},
		{"ssljson", ssljson.Analyzer},
		{"strconvparseignorederror", strconvparseignorederror.Analyzer},
		{"stringbytesroundtrip", stringbytesroundtrip.Analyzer},
		{"stringreplaceminusone", stringreplaceminusone.Analyzer},
		{"stringsconcatloop", stringsconcatloop.Analyzer},
		{"stringscountcontains", stringscountcontains.Analyzer},
		{"stringsindexcontains", stringsindexcontains.Analyzer},
		{"stringsindexhasprefix", stringsindexhasprefix.Analyzer},
		{"stringsjoinone", stringsjoinone.Analyzer},
		{"stringssplitfirst", stringssplitfirst.Analyzer},
		{"timeafterleak", timeafterleak.Analyzer},
		{"timesleepnocontext", timesleepnocontext.Analyzer},
		{"timenowsub", timenowsub.Analyzer},
		{"tolowerequalfold", tolowerequalfold.Analyzer},
		{"trimleftright", trimleftright.Analyzer},
		{"trimspacestringbytes", trimspacestringbytes.Analyzer},
		{"typeassertionnil", typeassertionnil.Analyzer},
		{"typeassertionokdiscarded", typeassertionokdiscarded.Analyzer},
		{"unchecked_deferredclose", unchecked_deferredclose.Analyzer},
		{"uncheckedsliceindex", uncheckedsliceindex.Analyzer},
		{"uncheckedtypeassertion", uncheckedtypeassertion.Analyzer},
		{"uncheckedflushreturn", uncheckedflushreturn.Analyzer},
		{"walkdirignoredeerror", walkdirignoredeerror.Analyzer},
		{"walkfuncerrshadow", walkfuncerrshadow.Analyzer},
		{"wgdonenotdeferred", wgdonenotdeferred.Analyzer},
		{"writebytestring", writebytestring.Analyzer},
		{"writefilepublicpermsensitive", writefilepublicpermsensitive.Analyzer},
	}
}

// TestSpec_PublicAPI_SubpackageAnalyzers validates that every analyzer
// subpackage documented in the README "Subpackages" table exposes a non-nil
// `Analyzer` entry point of type *analysis.Analyzer with its Name and Run wired,
// so each can be consumed by a go/analysis driver (multichecker/singlechecker).
func TestSpec_PublicAPI_SubpackageAnalyzers(t *testing.T) {
	t.Parallel()
	for _, d := range documentedAnalyzers() {
		t.Run(d.label, func(t *testing.T) {
			t.Parallel()
			require.NotNil(t, d.analyzer, "%s must expose a non-nil *analysis.Analyzer per the README Subpackages table", d.label)
			assert.IsType(t, (*analysis.Analyzer)(nil), d.analyzer, "%s.Analyzer should be *analysis.Analyzer for go/analysis drivers", d.label)
			assert.NotEmpty(t, d.analyzer.Name, "%s.Analyzer.Name should be set so go/analysis drivers can identify it", d.label)
			assert.NotNil(t, d.analyzer.Run, "%s.Analyzer.Run must be wired so the analyzer is executable", d.label)
		})
	}
}

// TestSpec_NamespaceExports_ErrorMessageAnalyzer validates the documented
// namespace-level compatibility alias `ErrorMessageAnalyzer` referenced in the
// README "Namespace exports" table.
// Spec: "ErrorMessageAnalyzer | Compatibility alias to pkg/linters/errormessage.Analyzer"
func TestSpec_NamespaceExports_ErrorMessageAnalyzer(t *testing.T) {
	t.Parallel()
	require.NotNil(t, linters.ErrorMessageAnalyzer,
		"linters.ErrorMessageAnalyzer must be a non-nil compatibility alias per the README")
	assert.Same(t, errormessage.Analyzer, linters.ErrorMessageAnalyzer,
		"linters.ErrorMessageAnalyzer should be the same *analysis.Analyzer as errormessage.Analyzer")
}

// TestSpec_Constants_DefaultMaxParams validates the documented default
// "8 parameters" threshold for the excessivefuncparams analyzer.
// Spec: "excessivefuncparams ... defaults to 8 parameters (DefaultMaxParams)."
func TestSpec_Constants_DefaultMaxParams(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 8, excessivefuncparams.DefaultMaxParams,
		"DefaultMaxParams should match the documented default of 8")
}

// TestSpec_Constants_DefaultMaxLines validates the documented default
// "60 lines" threshold for the largefunc analyzer.
// Spec: "largefunc ... defaults to 60 lines (DefaultMaxLines)."
func TestSpec_Constants_DefaultMaxLines(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 60, largefunc.DefaultMaxLines,
		"DefaultMaxLines should match the documented default of 60")
}

// TestSpec_DesignDecision_MaxParamsFlag validates the documented "-max-params"
// analyzer flag for excessivefuncparams.
// Spec: "excessivefuncparams exposes a -max-params analyzer flag"
func TestSpec_DesignDecision_MaxParamsFlag(t *testing.T) {
	t.Parallel()
	flag := excessivefuncparams.Analyzer.Flags.Lookup("max-params")
	require.NotNil(t, flag, "excessivefuncparams should expose a -max-params flag per the spec")
}

// TestSpec_DesignDecision_MaxLinesFlag validates the documented "-max-lines"
// analyzer flag for largefunc.
// Spec: "largefunc exposes a -max-lines analyzer flag"
func TestSpec_DesignDecision_MaxLinesFlag(t *testing.T) {
	t.Parallel()
	flag := largefunc.Analyzer.Flags.Lookup("max-lines")
	require.NotNil(t, flag, "largefunc should expose a -max-lines flag per the spec")
}

// TestSpec_UsageExample_AnalyzersUsable validates the documented usage pattern:
// each documented Analyzer can be referenced (e.g. passed to a
// multichecker/singlechecker slice). The README "Usage Examples" block assigns
// `_ = <subpackage>.Analyzer` for the documented analyzers; this test exercises
// the same pattern across all documented subpackages.
func TestSpec_UsageExample_AnalyzersUsable(t *testing.T) {
	t.Parallel()
	for _, d := range documentedAnalyzers() {
		assert.NotNil(t, d.analyzer, "documented Analyzer %q should be usable in a multichecker/singlechecker slice", d.label)
	}
}

// TestSpec_PublicAPI_All validates that linters.All() (the canonical,
// importable registry) and documentedAnalyzers() (the spec_test hand-list
// derived from the README Subpackages table) are equal sets — bidirectionally.
//
// A registered analyzer absent from any doc surface (e.g. sprintfbool added to
// cmd/linters/main.go without updating docs) causes this test to fail, closing
// the recurring doc-sync drift gap (gh-aw#40436, #45185, #46131, #46527,
// #46707, #46977).
func TestSpec_PublicAPI_All(t *testing.T) {
	t.Parallel()
	allAnalyzers := linters.All()
	documented := documentedAnalyzers()

	registryNames := make(map[string]struct{}, len(allAnalyzers))
	for _, a := range allAnalyzers {
		registryNames[a.Name] = struct{}{}
	}

	documentedNames := make(map[string]struct{}, len(documented))
	for _, d := range documented {
		documentedNames[d.analyzer.Name] = struct{}{}
	}

	// Every registered analyzer must appear in documentedAnalyzers().
	for name := range registryNames {
		assert.Contains(t, documentedNames, name,
			"analyzer %q is in linters.All() but missing from documentedAnalyzers() in spec_test.go; "+
				"add it to documentedAnalyzers(), doc.go, and README.md", name)
	}

	// Every documented analyzer must appear in the registry.
	for name := range documentedNames {
		assert.Contains(t, registryNames, name,
			"analyzer %q is in documentedAnalyzers() but missing from linters.All(); "+
				"add it to pkg/linters/registry.go and cmd/linters/main.go", name)
	}

	assert.Len(t, allAnalyzers, len(documented),
		"linters.All() has %d analyzers but documentedAnalyzers() has %d; "+
			"keep both in sync when adding or removing a linter",
		len(allAnalyzers), len(documented))
}
