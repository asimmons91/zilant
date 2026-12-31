package rbssigs

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/asimmons91/zilant/internal/metadata"
)

func TestEmbeddedLoadImmutabilityConcurrencyAndNoOverrides(t *testing.T) {
	reg, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	ids := reg.ProfileIDs()
	if len(ids) != 1 || ids[0] != metadata.ProfileID725 {
		t.Fatalf("profile ids = %v", ids)
	}
	view, err := Load(metadata.ProfileID725)
	if err != nil {
		t.Fatal(err)
	}
	if view.ProfileID() != metadata.ProfileID725 {
		t.Fatalf("profile id = %q", view.ProfileID())
	}
	if _, ok := view.Layer("core"); !ok {
		t.Fatal("core layer missing")
	}
	dragon, ok := view.Layer("dragonruby")
	if !ok {
		t.Fatal("dragonruby layer missing")
	}
	if len(dragon.ParsedResults()) == 0 {
		t.Fatal("parsed RBS results missing")
	}
	for _, res := range dragon.ParsedResults() {
		if !res.FullyParsed || len(res.Diagnostics) != 0 || res.Tree == nil {
			t.Fatalf("embedded RBS result not fully parsed: %+v", res.Diagnostics)
		}
	}
	cp := view.CoreProfile()
	if cp.Coverage.Total == 0 {
		t.Fatal("core profile empty")
	}
	var moduleFn metadata.CoreProfileEntity
	var moduleFnAlias string
	for _, e := range view.CoreEntities() {
		if e.Kind == "module-function" && e.Status == "available" && len(e.Aliases) > 0 {
			moduleFn = e
			moduleFnAlias = e.Aliases[0]
			break
		}
	}
	if moduleFn.ID != "" {
		got, ok := view.CoreEntity(moduleFnAlias)
		if !ok || got.ID != moduleFn.ID {
			t.Fatalf("core alias %q did not resolve to %q: %+v %v", moduleFnAlias, moduleFn.ID, got, ok)
		}
	}
	// Mutating returned views must not affect the immutable embedded view.
	sp := view.SignaturePack()
	sp.Layers[0].Declarations[0].ID = "Mutated"
	j := view.Joins()
	j.Rows[0].ID = "Mutated"
	decls := dragon.Declarations()
	decls[0].ID = "Mutated"
	files := dragon.Files()
	for p := range files {
		files[p][0] = 'X'
	}
	if b, ok := dragon.File("dragonruby/dragonruby.rbs"); !ok || len(b) == 0 {
		t.Fatal("dragon source file missing")
	} else if b[0] == 'X' {
		t.Fatal("File returned shared embedded bytes")
	}
	if got := view.SignaturePack().Layers[0].Declarations[0].ID; got == "Mutated" {
		t.Fatal("signature pack view shares mutable declarations")
	}
	if got := view.Joins().Rows[0].ID; got == "Mutated" {
		t.Fatal("joins view shares mutable rows")
	}
	if got := dragon.Declarations()[0].ID; got == "Mutated" {
		t.Fatal("layer declarations share mutable data")
	}
	parsed := dragon.ParsedResults()
	if len(parsed) == 0 || len(parsed[0].Source) == 0 || len(parsed[0].Declarations) == 0 {
		t.Fatal("parsed results missing")
	}
	parsed[0].Source[0] = 'X'
	parsed[0].Declarations[0].Name = "Mutated"
	parsedAgain := dragon.ParsedResults()
	if parsedAgain[0].Source[0] == 'X' || parsedAgain[0].Declarations[0].Name == "Mutated" {
		t.Fatal("ParsedResults shares mutable parser state across calls")
	}
	// Environment variables and working directory must not redirect or override
	// embedded loading; no repository or external files are consulted.
	dir := t.TempDir()
	bogus := filepath.Join(dir, "manifest.json")
	if err := os.WriteFile(bogus, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZILANT_RBS_PACKS", dir)
	t.Setenv("ZILANT_DRAGONRUBY_PATH", dir)
	oldWD, wdErr := os.Getwd()
	if wdErr != nil {
		t.Fatal(wdErr)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	view2, err := Load(metadata.ProfileID725)
	if chErr := os.Chdir(oldWD); chErr != nil {
		t.Fatal(chErr)
	}
	if err != nil || view2.SignaturePack().CombinedContentSHA256 != view.SignaturePack().CombinedContentSHA256 {
		t.Fatalf("env/cwd override affected embedded loader: %v", err)
	}
	if _, err := Load("dragonruby-9.99"); err == nil || !strings.Contains(err.Error(), "unknown embedded signature-pack profile") {
		t.Fatalf("unknown profile err = %v", err)
	}
	// Concurrent readers safe under -race.
	var wg sync.WaitGroup
	errCh := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 25; n++ {
				v, lerr := Load(metadata.ProfileID725)
				if lerr != nil {
					errCh <- lerr
					return
				}
				cp := v.CoreProfile()
				_ = cp.Coverage.Total
				_ = v.SignaturePack().CombinedContentSHA256
				_ = v.Joins().Coverage.Total
				if l, ok := v.Layer("core"); !ok || len(l.Declarations()) == 0 {
					errCh <- os.ErrInvalid
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for lerr := range errCh {
		t.Fatal(lerr)
	}
}

func hashHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func buildMapPack(t *testing.T, coreSrc, dragonSrc string, coreDecls, dragonDecls []metadata.RBSSignatureDeclaration, mutate func(*metadata.RBSSignaturePack)) (fstest.MapFS, *metadata.Pack) {
	t.Helper()
	coreBytes := []byte(coreSrc)
	dragonBytes := []byte(dragonSrc)
	coreFile := metadata.RBSFileHash{Path: "core/core.rbs", SHA256: hashHex(coreBytes)}
	dragonFile := metadata.RBSFileHash{Path: "dragonruby/dragonruby.rbs", SHA256: hashHex(dragonBytes)}
	coreLayer := metadata.RBSSignatureLayer{
		ID: "core", Order: 1, SourceFiles: []metadata.RBSFileHash{coreFile},
		ContentSHA256: metadata.ComputeSignatureLayerContentHash([]metadata.RBSFileHash{coreFile}),
		Declarations:  coreDecls, Counts: metadata.ComputeSignatureCounts(coreDecls),
		Provenance: []string{"test"},
	}
	dragonLayer := metadata.RBSSignatureLayer{
		ID: "dragonruby", Order: 2, SourceFiles: []metadata.RBSFileHash{dragonFile},
		ContentSHA256: metadata.ComputeSignatureLayerContentHash([]metadata.RBSFileHash{dragonFile}),
		Declarations:  dragonDecls, Counts: metadata.ComputeSignatureCounts(dragonDecls),
		Provenance: []string{"test"},
	}
	manifest := metadata.RBSSignaturePack{
		SchemaVersion: 1, ID: "sigpack-dragonruby-7.25", Version: "1",
		EngineProfileID: metadata.ProfileID725, ReleaseVersion: "7.25",
		ParserLanguage: "rbs-4.4.1", ParserSchemaVersion: 1,
		Layers:        []metadata.RBSSignatureLayer{coreLayer, dragonLayer},
		EmbeddedAsset: "internal/rbssigs/packs/dragonruby-7.25",
		Attribution: []metadata.RBSAttribution{
			{Subject: "rbs", License: "BSD-2-Clause", Copyright: "c", Source: "s"},
			{Subject: "mruby", License: "MIT", Copyright: "c", Source: "s"},
		},
		Provenance: []string{"test"}, Reviewer: "test",
	}
	manifest.CombinedContentSHA256 = metadata.ComputeSignatureCombinedHash(manifest.Layers)
	manifest.Counts = metadata.RBSSignatureCounts{
		Declarations: coreLayer.Counts.Declarations + dragonLayer.Counts.Declarations,
		Methods:      coreLayer.Counts.Methods + dragonLayer.Counts.Methods,
		Signed:       coreLayer.Counts.Signed + dragonLayer.Counts.Signed,
		Untyped:      coreLayer.Counts.Untyped + dragonLayer.Counts.Untyped,
		Deferred:     coreLayer.Counts.Deferred + dragonLayer.Counts.Deferred,
	}
	if mutate != nil {
		mutate(&manifest)
	}
	manifestBytes, err := metadata.CanonicalJSON(manifest, true)
	if err != nil {
		t.Fatal(err)
	}
	manifestBytes = append(manifestBytes, '\n')
	pack := &metadata.Pack{
		ProfileID: metadata.ProfileID725, ReleaseVersion: "7.25",
		RBS: metadata.RBSCatalog{SignaturePacks: []metadata.RBSSignaturePack{manifest}},
	}
	fsys := fstest.MapFS{
		"dragonruby-7.25/manifest.json":             {Data: manifestBytes},
		"dragonruby-7.25/core/core.rbs":             {Data: coreBytes},
		"dragonruby-7.25/dragonruby/dragonruby.rbs": {Data: dragonBytes},
	}
	return fsys, pack
}

func TestLoadProfileFromFSRejectsCorruption(t *testing.T) {
	coreDecls := []metadata.RBSSignatureDeclaration{{ID: "Object", Kind: "class", Status: "signed"}}
	dragonDecls := []metadata.RBSSignatureDeclaration{{ID: "DR", Kind: "module", Status: "signed"}}
	coreSrc := "class Object\nend\n"
	dragonSrc := "module DR\nend\n"
	fsys, pack := buildMapPack(t, coreSrc, dragonSrc, coreDecls, dragonDecls, nil)
	if _, err := loadProfileFromFS(fsys, pack); err != nil {
		t.Fatalf("valid minimal pack rejected: %v", err)
	}
	// SHA mismatch.
	tampered := fstest.MapFS{}
	for k, v := range fsys {
		tampered[k] = v
	}
	tampered["dragonruby-7.25/core/core.rbs"] = &fstest.MapFile{Data: []byte("class Object\n  # x\nend\n")}
	if _, err := loadProfileFromFS(tampered, pack); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("hash mismatch err = %v", err)
	}
	// Missing file.
	missing := fstest.MapFS{}
	for k, v := range fsys {
		if k != "dragonruby-7.25/dragonruby/dragonruby.rbs" {
			missing[k] = v
		}
	}
	if _, err := loadProfileFromFS(missing, pack); err == nil || !strings.Contains(err.Error(), "missing from signature pack") {
		t.Fatalf("missing file err = %v", err)
	}
	// Unmanifested extra file in the pack directory.
	extra := fstest.MapFS{}
	for k, v := range fsys {
		extra[k] = v
	}
	extra["dragonruby-7.25/extra.rbs"] = &fstest.MapFile{Data: []byte("class Extra\nend\n")}
	if _, err := loadProfileFromFS(extra, pack); err == nil || !strings.Contains(err.Error(), "unmanifested file") {
		t.Fatalf("extra file err = %v", err)
	}
	// Invalid RBS source with consistent hashes.
	badFS, badPack := buildMapPack(t, "class Object\n  def broken(:\nend\n", dragonSrc, coreDecls, dragonDecls, nil)
	if _, err := loadProfileFromFS(badFS, badPack); err == nil || !strings.Contains(err.Error(), "not fully parsed") {
		t.Fatalf("invalid RBS err = %v", err)
	}
	// Undeclared RBS member (manifest lists only class, source has method).
	undeclaredFS, undeclaredPack := buildMapPack(t, "class Object\n  def to_s: () -> String\nend\n", dragonSrc, coreDecls, dragonDecls, nil)
	if _, err := loadProfileFromFS(undeclaredFS, undeclaredPack); err == nil || !strings.Contains(err.Error(), "declaration count mismatch") {
		t.Fatalf("undeclared member err = %v", err)
	}
	// Missing declaration in RBS.
	extraDecl := []metadata.RBSSignatureDeclaration{
		{ID: "Object", Kind: "class", Status: "signed"},
		{ID: "Object#to_s", Kind: "instance-method", Owner: "Object", Status: "signed"},
	}
	missingDeclFS, missingDeclPack := buildMapPack(t, "class Object\nend\n", dragonSrc, extraDecl, dragonDecls, nil)
	if _, err := loadProfileFromFS(missingDeclFS, missingDeclPack); err == nil || !strings.Contains(err.Error(), "declaration count mismatch") {
		t.Fatalf("missing RBS member err = %v", err)
	}
	// Manifest validation failure (missing MIT license).
	badAttrFS, badAttrPack := buildMapPack(t, coreSrc, dragonSrc, coreDecls, dragonDecls, func(sp *metadata.RBSSignaturePack) {
		sp.Attribution = sp.Attribution[:1]
	})
	if _, err := loadProfileFromFS(badAttrFS, badAttrPack); err == nil || !strings.Contains(err.Error(), "attribution must include") {
		t.Fatalf("attribution err = %v", err)
	}
	// Manifest diverges from metadata reference.
	divergedPack := *pack
	divergedPack.RBS.SignaturePacks = []metadata.RBSSignaturePack{pack.RBS.SignaturePacks[0]}
	divergedPack.RBS.SignaturePacks[0].Version = "2"
	if _, err := loadProfileFromFS(fsys, &divergedPack); err == nil {
		t.Fatal("manifest divergence was not rejected")
	}
	// Pack size budget.
	bigFS, bigPack := buildMapPack(t, "class Object\n  "+strings.Repeat("# padding\n  ", 260000)+"\nend\n", dragonSrc, coreDecls, dragonDecls, nil)
	if _, err := loadProfileFromFS(bigFS, bigPack); err == nil || !strings.Contains(err.Error(), "size budget") {
		t.Fatalf("size budget err = %v", err)
	}
}

func TestCoverageReportAndCommittedVerification(t *testing.T) {
	b1, err := EmbeddedCoverageBytes(metadata.ProfileID725)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := EmbeddedCoverageBytes(metadata.ProfileID725)
	if err != nil {
		t.Fatal(err)
	}
	if string(b1) != string(b2) {
		t.Fatal("coverage report not deterministic")
	}
	report, err := UnmarshalCoverage(b1)
	if err != nil {
		t.Fatal(err)
	}
	if report.SchemaVersion != 1 || report.ProfileID != metadata.ProfileID725 || len(report.Packs) != 1 || len(report.Packs[0].Layers) != 2 {
		t.Fatalf("coverage report = %+v", report)
	}
	if report.Packs[0].SourceBytes == 0 || report.Packs[0].ManifestBytes == 0 || report.Availability.Total == 0 {
		t.Fatalf("coverage report sizes = %+v", report.Packs[0])
	}
	if report.UncertainEntities == nil || report.AbsentEntities == nil || len(report.AbsentEntities) == 0 {
		t.Fatalf("coverage report entities = uncertain:%d absent:%d", len(report.UncertainEntities), len(report.AbsentEntities))
	}
	if len(report.PatchChanged) == 0 || report.SignatureCoverage.Methods == 0 || report.JoinCoverage.Total == 0 {
		t.Fatalf("coverage report counts = %+v", report)
	}
	if err := VerifyCommitted(filepath.Join("..", "..")); err != nil {
		t.Fatalf("committed verification failed: %v", err)
	}
	if err := VerifyCommitted(t.TempDir()); err == nil {
		t.Fatal("empty repo root should fail committed verification")
	}
	// Missing source file in coverage building fails.
	view, err := Load(metadata.ProfileID725)
	if err != nil {
		t.Fatal(err)
	}
	sp := view.SignaturePack()
	mp, _ := metadata.Default()
	mpPack, _ := mp.ProfileByID(metadata.ProfileID725)
	if _, _, err := BuildCoverageReport(mpPack.RBS.CoreProfile, sp, mpPack.RBS.Joins, map[string][]byte{"manifest.json": []byte("{}")}); err == nil || !strings.Contains(err.Error(), "missing signature source") {
		t.Fatalf("missing report source err = %v", err)
	}
}
