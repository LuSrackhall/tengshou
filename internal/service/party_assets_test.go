package service_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
	"github.com/LuSrackhall/tengshou/internal/store"
)

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{uint8(x % 255), uint8(y % 255), 120, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// v0.2: new archives created through the archive surface must carry an ID
// number; the rule is opt-in so bulk imports keep working.
func TestSavePartyRequiresIDNumberWhenRequested(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	_, _, err := svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyPerson, Name: "无证件号", RequireIDNumber: true,
	})
	if err == nil || !strings.Contains(err.Error(), "证件号") {
		t.Fatalf("missing id_number should fail, got %v", err)
	}
	// Existing party may stay empty when edited.
	party, _, err := svc.SaveParty(ctx, service.PartyInput{Kind: model.PartyPerson, Name: "存量档案"})
	if err != nil {
		t.Fatalf("legacy create without flag: %v", err)
	}
	if _, _, err := svc.SaveParty(ctx, service.PartyInput{
		ID: party.ID, Kind: model.PartyPerson, Name: "存量档案", RequireIDNumber: true,
	}); err != nil {
		t.Fatalf("editing a legacy archive must not require id_number: %v", err)
	}
}

func TestSavePartyRejectsDuplicateDocument(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	if _, _, err := svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyPerson, Name: "甲", IDNumber: "110101199001011234",
	}); err != nil {
		t.Fatalf("create first: %v", err)
	}
	_, _, err := svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyPerson, Name: "乙", IDNumber: "110101199001011234",
	})
	if code := businessCode(t, err); code != "duplicate_document" {
		t.Fatalf("duplicate document code = %q, want duplicate_document", code)
	}
	if err == nil || !strings.Contains(err.Error(), "居民身份证") || !strings.Contains(err.Error(), "甲") {
		t.Fatalf("duplicate error should name the type and archive: %v", err)
	}
}

// 档案「本方」标记（te-piwjf）：SaveParty 读写 is_self，编辑时可切换，
// 未勾选（零值）保持 false。
func TestSavePartyPersistsSelfFlag(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	party, _, err := svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyOrganization, Name: "本方出租单位",
		IDNumber: "91330100SELF00001", IsSelf: true,
	})
	if err != nil {
		t.Fatalf("save self party: %v", err)
	}
	stored, err := rd.GetParty(ctx, party.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !stored.IsSelf {
		t.Fatalf("is_self not persisted: %+v", stored)
	}
	// 取消勾选后回落 false。
	if _, _, err := svc.SaveParty(ctx, service.PartyInput{
		ID: party.ID, Kind: model.PartyOrganization, Name: "本方出租单位",
		IDNumber: "91330100SELF00001",
	}); err != nil {
		t.Fatalf("unmark self party: %v", err)
	}
	stored, err = rd.GetParty(ctx, party.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.IsSelf {
		t.Fatalf("is_self should clear when unchecked: %+v", stored)
	}
	// 普通相对方默认 false。
	other, _, err := svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyPerson, Name: "相对方租户", IDNumber: "330102199001010019",
	})
	if err != nil {
		t.Fatal(err)
	}
	if other.IsSelf {
		t.Fatalf("counterparty must default is_self=false: %+v", other)
	}
}

func TestPartyIDPhotoRoundTrip(t *testing.T) {
	svc, _, _ := openService(t)
	dir := t.TempDir()
	svc.SetDataDir(dir)
	ctx := context.Background()
	party, _, err := svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyPerson, Name: "证件照用户", IDNumber: "110101199001011234", RequireIDNumber: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	raw := testPNG(t, 2000, 1000)
	updated, err := svc.SavePartyIDPhoto(ctx, party.ID, model.PartyPhotoFront, raw)
	if err != nil {
		t.Fatalf("save photo: %v", err)
	}
	if updated.IDFrontPath == "" || updated.IDFrontSHA256 == "" {
		t.Fatalf("party photo not recorded: %+v", updated)
	}
	full := filepath.Join(dir, filepath.FromSlash(updated.IDFrontPath))
	info, err := os.Stat(full)
	if err != nil {
		t.Fatalf("stat stored photo: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("photo perm = %#o, want 0600", info.Mode().Perm())
	}
	// The asset directory is private as well.
	dirInfo, err := os.Stat(filepath.Join(dir, "assets", "party-id-photos"))
	if err != nil {
		t.Fatalf("stat photo dir: %v", err)
	}
	if dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("photo dir perm = %#o, want 0700", dirInfo.Mode().Perm())
	}
	data, err := os.ReadFile(full)
	if err != nil {
		t.Fatal(err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format != "jpeg" {
		t.Fatalf("stored photo format = %q err=%v", format, err)
	}
	if cfg.Width > 1600 || cfg.Height > 1600 {
		t.Fatalf("stored photo not scaled: %dx%d", cfg.Width, cfg.Height)
	}
	served, err := svc.PartyIDPhoto(ctx, party.ID, model.PartyPhotoFront)
	if err != nil {
		t.Fatalf("read photo: %v", err)
	}
	sum := sha256.Sum256(served)
	if hex.EncodeToString(sum[:]) != updated.IDFrontSHA256 {
		t.Fatalf("digest mismatch")
	}
	if _, err := svc.PartyIDPhoto(ctx, party.ID, model.PartyPhotoBack); err == nil {
		t.Fatal("missing back photo should fail")
	}
}

func TestAttachPartySignatureAndLookup(t *testing.T) {
	svc, _, _ := openService(t)
	dir := t.TempDir()
	svc.SetDataDir(dir)
	ctx := context.Background()
	party, _, err := svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyPerson, Name: "签名用户", IDNumber: "110101199001011234", RequireIDNumber: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	raw := testPNG(t, 8, 4)
	sum := sha256.Sum256(raw)
	sig, err := svc.SaveSignature(ctx, service.SignatureInput{
		PartyID: party.ID, SignerName: party.Name,
		ImagePNG: raw, SHA256: hex.EncodeToString(sum[:]), WidthPx: 8, HeightPx: 4,
	})
	if err != nil {
		t.Fatalf("save signature: %v", err)
	}
	if err := svc.AttachPartySignature(ctx, party.ID, sig.ID); err != nil {
		t.Fatalf("attach: %v", err)
	}
	stored, err := svc.PartySignatureImage(ctx, party.ID)
	if err != nil {
		t.Fatalf("read party signature: %v", err)
	}
	if !bytes.Equal(stored, raw) {
		t.Fatal("party signature bytes changed")
	}
}

func TestEnrollPartyCreatesArchiveWithAssets(t *testing.T) {
	svc, rd, _ := openService(t)
	dir := t.TempDir()
	svc.SetDataDir(dir)
	ctx := context.Background()
	sigPNG := testPNG(t, 30, 10)
	sum := sha256.Sum256(sigPNG)
	party, err := svc.EnrollParty(ctx, service.EnrollPartyInput{
		Name:            "自助租户",
		IDNumber:        "330102198001010011",
		IDFront:         testPNG(t, 40, 30),
		IDBack:          testPNG(t, 40, 30),
		SignaturePNG:    sigPNG,
		SignatureSHA256: hex.EncodeToString(sum[:]),
		SignatureWidth:  30,
		SignatureHeight: 10,
	})
	if err != nil {
		t.Fatalf("enroll: %v", err)
	}
	if party.IDFrontPath == "" || party.IDBackPath == "" || party.SignatureID == "" {
		t.Fatalf("enrollment assets missing: %+v", party)
	}
	// An omitted kind keeps the historical default: natural person.
	if party.Kind != model.PartyPerson {
		t.Fatalf("default enrolled kind = %q, want person", party.Kind)
	}
	// 未传 doc_type 时按档案类型取默认证件类型（个人 → 身份证）。
	stored, err := rd.GetParty(ctx, party.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Documents) != 1 || stored.Documents[0].Type != model.PartyDocIDCard ||
		stored.Documents[0].Number != "330102198001010011" || !stored.Documents[0].Primary {
		t.Fatalf("default enrolled documents = %+v", stored.Documents)
	}
	// Phone self-enrollment is always a counterparty, never our own side.
	if party.IsSelf {
		t.Fatalf("self-enrolled party must default is_self=false: %+v", party)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(party.IDFrontPath))); err != nil {
		t.Fatalf("front photo file: %v", err)
	}
	if _, err := svc.PartySignatureImage(ctx, party.ID); err != nil {
		t.Fatalf("party signature: %v", err)
	}
	// A second enrollment with the same ID number is rejected with a
	// machine-readable business error the phone page can show.
	_, err = svc.EnrollParty(ctx, service.EnrollPartyInput{
		Name:            "重复租户",
		IDNumber:        "330102198001010011",
		IDFront:         testPNG(t, 40, 30),
		IDBack:          testPNG(t, 40, 30),
		SignaturePNG:    sigPNG,
		SignatureSHA256: hex.EncodeToString(sum[:]),
		SignatureWidth:  30,
		SignatureHeight: 10,
	})
	if code := businessCode(t, err); code != "duplicate_document" {
		t.Fatalf("duplicate code = %q, want duplicate_document", code)
	}
}

func TestEnrollPartyKindOrganization(t *testing.T) {
	svc, rd, _ := openService(t)
	svc.SetDataDir(t.TempDir())
	ctx := context.Background()
	sigPNG := testPNG(t, 12, 6)
	sum := sha256.Sum256(sigPNG)
	party, err := svc.EnrollParty(ctx, service.EnrollPartyInput{
		Kind:            "单位",
		Name:            "自助单位租户",
		IDNumber:        "91330100MA2ENROLL01",
		IDFront:         testPNG(t, 20, 12),
		IDBack:          testPNG(t, 20, 12),
		SignaturePNG:    sigPNG,
		SignatureSHA256: hex.EncodeToString(sum[:]),
		SignatureWidth:  12,
		SignatureHeight: 6,
	})
	if err != nil {
		t.Fatalf("enroll organization: %v", err)
	}
	if party.Kind != model.PartyOrganization {
		t.Fatalf("enrolled kind = %q, want organization", party.Kind)
	}
	stored, err := rd.GetParty(ctx, party.ID)
	if err != nil {
		t.Fatalf("read enrolled party: %v", err)
	}
	if stored.Kind != model.PartyOrganization {
		t.Fatalf("stored kind = %q, want organization", stored.Kind)
	}
	// 未传 doc_type 时按档案类型取默认证件类型（单位 → 统一社会信用代码）。
	if len(stored.Documents) != 1 || stored.Documents[0].Type != model.PartyDocCreditCode ||
		stored.Documents[0].Number != "91330100MA2ENROLL01" || !stored.Documents[0].Primary {
		t.Fatalf("organization default documents = %+v", stored.Documents)
	}
}

func TestReusePartySignatureOnContract(t *testing.T) {
	svc, rd, _ := openService(t)
	dir := t.TempDir()
	svc.SetDataDir(dir)
	ctx := context.Background()
	party := mustParty(t, svc, "复用签名用户")
	contract := mustContract(t, svc, service.ContractInput{Title: "复用签名合同", PartyBID: party.ID})

	raw := testPNG(t, 8, 4)
	sum := sha256.Sum256(raw)
	sig, err := svc.SaveSignature(ctx, service.SignatureInput{
		PartyID: party.ID, SignerName: party.Name,
		ImagePNG: raw, SHA256: hex.EncodeToString(sum[:]), WidthPx: 8, HeightPx: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AttachPartySignature(ctx, party.ID, sig.ID); err != nil {
		t.Fatal(err)
	}
	reused, err := svc.ReusePartySignature(ctx, contract.ID, party.ID)
	if err != nil {
		t.Fatalf("reuse: %v", err)
	}
	if reused.ContractID != contract.ID || reused.PartyID != party.ID {
		t.Fatalf("reused signature links = %+v", reused)
	}
	if reused.Source != model.SignatureSourceArchive || reused.AssetPath != sig.AssetPath {
		t.Fatalf("reused signature = %+v", reused)
	}
	// REQ-002: the change log distinguishes the two signature sources. The
	// archive reuse is audited as such, while the on-site capture that created
	// the archive signature stays labelled 现场手写.
	reuseLogs, err := rd.ListChangeLogs(ctx, store.ChangeFilter{EntityID: contract.ID, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	reuseAudit := false
	for _, entry := range reuseLogs.Items {
		if strings.Contains(entry.Summary, "来源：档案复用") {
			reuseAudit = true
		}
	}
	if !reuseAudit {
		t.Fatalf("missing archive-reuse source change log: %+v", reuseLogs.Items)
	}
	captureLogs, err := rd.ListChangeLogs(ctx, store.ChangeFilter{EntityID: party.ID, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	captureAudit := false
	for _, entry := range captureLogs.Items {
		if strings.Contains(entry.Summary, "来源：现场手写") {
			captureAudit = true
		}
	}
	if !captureAudit {
		t.Fatalf("missing on-site capture source change log: %+v", captureLogs.Items)
	}
	// v0.2 D3=B: archive reuse stamps as-is and is not bound to one content
	// version, so the reused row carries no content digest.
	if reused.ContentSHA256 != "" {
		t.Fatalf("reused signature should not bind a content version: %q", reused.ContentSHA256)
	}
	// Editing the contract content later must not force a re-confirmation.
	if _, _, err := svc.SaveContract(ctx, service.ContractInput{
		ID: contract.ID, ContractNo: contract.ContractNo, Year: contract.Year,
		Title: "复用签名合同（改名）", PartyBID: party.ID, Amount: contract.Amount,
	}); err != nil {
		t.Fatalf("update contract: %v", err)
	}
	again, err := svc.ReusePartySignature(ctx, contract.ID, party.ID)
	if err != nil {
		t.Fatalf("reuse after content change: %v", err)
	}
	if again.ID != reused.ID {
		t.Fatalf("reuse should stay idempotent across content changes: %s vs %s", again.ID, reused.ID)
	}

	// Replacing the archive signature only affects future reuse: the row
	// already linked to the contract keeps pointing at the original asset.
	replacementRaw := testPNG(t, 9, 5)
	replacementSum := sha256.Sum256(replacementRaw)
	replacement, err := svc.SaveSignature(ctx, service.SignatureInput{
		PartyID: party.ID, SignerName: party.Name,
		ImagePNG: replacementRaw, SHA256: hex.EncodeToString(replacementSum[:]), WidthPx: 9, HeightPx: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AttachPartySignature(ctx, party.ID, replacement.ID); err != nil {
		t.Fatal(err)
	}
	stored, err := rd.GetSignature(ctx, reused.ID)
	if err != nil {
		t.Fatalf("read linked signature: %v", err)
	}
	if stored.AssetPath != sig.AssetPath || stored.SHA256 != reused.SHA256 {
		t.Fatalf("archive replacement changed a linked signature: %+v", stored)
	}
	fresh, err := svc.ReusePartySignature(ctx, contract.ID, party.ID)
	if err != nil {
		t.Fatalf("reuse after archive replacement: %v", err)
	}
	if fresh.ID == reused.ID || fresh.AssetPath != replacement.AssetPath {
		t.Fatalf("new reuse should use the replacement asset: %+v", fresh)
	}

	// A party without an archive signature cannot be reused.
	other := mustParty(t, svc, "无档案签名")
	if _, err := svc.ReusePartySignature(ctx, contract.ID, other.ID); err == nil {
		t.Fatal("party without archive signature should fail")
	}
}

func TestNormalizeIDPhotoRejectsBadInput(t *testing.T) {
	if _, err := service.NormalizeIDPhoto(nil); err == nil {
		t.Fatal("empty image should fail")
	}
	if _, err := service.NormalizeIDPhoto([]byte("not an image")); err == nil {
		t.Fatal("invalid image should fail")
	}
	// A valid JPEG also works (phone capture path).
	img := image.NewRGBA(image.Rect(0, 0, 20, 20))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	photo, err := service.NormalizeIDPhoto(buf.Bytes())
	if err != nil {
		t.Fatalf("jpeg input: %v", err)
	}
	if len(photo.JPEG) == 0 || photo.SHA256 == "" {
		t.Fatalf("normalized photo = %+v", photo)
	}
}

// v0.2: every required field of a self-enrollment submission is validated with
// a Chinese, field-specific message before any archive is created.
func TestEnrollPartyValidation(t *testing.T) {
	svc, _, _ := openService(t)
	svc.SetDataDir(t.TempDir())
	ctx := context.Background()
	sigPNG := testPNG(t, 12, 6)
	sum := sha256.Sum256(sigPNG)
	base := func() service.EnrollPartyInput {
		return service.EnrollPartyInput{
			Name:            "待补全",
			IDNumber:        "330102198001019999",
			IDFront:         testPNG(t, 20, 12),
			IDBack:          testPNG(t, 20, 12),
			SignaturePNG:    sigPNG,
			SignatureSHA256: hex.EncodeToString(sum[:]),
			SignatureWidth:  12,
			SignatureHeight: 6,
		}
	}
	cases := []struct {
		name   string
		want   string
		mutate func(*service.EnrollPartyInput)
	}{
		{"姓名缺失", "姓名", func(in *service.EnrollPartyInput) { in.Name = "  " }},
		{"证件号缺失", "证件号", func(in *service.EnrollPartyInput) { in.IDNumber = "" }},
		{"证件照正面缺失", "证件照正面", func(in *service.EnrollPartyInput) { in.IDFront = nil }},
		{"证件照反面缺失", "证件照反面", func(in *service.EnrollPartyInput) { in.IDBack = nil }},
		{"手写签名缺失", "手写签名", func(in *service.EnrollPartyInput) { in.SignaturePNG = nil }},
		{"类型非法", "类型", func(in *service.EnrollPartyInput) { in.Kind = "company" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := base()
			tc.mutate(&in)
			_, err := svc.EnrollParty(ctx, in)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("EnrollParty error = %v, want message containing %q", err, tc.want)
			}
		})
	}
}

func TestPartyArchiveSealRoundTripAndReuse(t *testing.T) {
	svc, _, _ := openService(t)
	svc.SetDataDir(t.TempDir())
	ctx := context.Background()
	party := mustParty(t, svc, "企业租户")
	contract := mustContract(t, svc, service.ContractInput{
		Title: "档案公章复用合同", PartyBID: party.ID, Status: model.ContractDraft,
	})

	rawSeal := testPNG(t, 140, 120)
	updated, record, err := svc.SavePartySealImage(ctx, party.ID, rawSeal, model.PartyAssetSourceAppUpload)
	if err != nil {
		t.Fatalf("save party seal: %v", err)
	}
	if updated.SealAssetID == "" || updated.SealSource != model.PartyAssetSourceAppUpload {
		t.Fatalf("party seal not recorded: %+v", updated)
	}
	if record.PartyID != "" {
		t.Fatalf("archive seal must not claim seal_assets.party_id: %q", record.PartyID)
	}
	got, err := svc.PartySealImage(ctx, party.ID)
	if err != nil || len(got) == 0 {
		t.Fatalf("read party seal: %v", err)
	}
	// The archive seal only participates through an explicit contract link:
	// unchecking "使用档案公章" in the form must keep it off the PDF.
	all, _, err := svc.SealsForContract(ctx, contract)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range all {
		if item.ID == record.ID {
			t.Fatalf("archive seal %s must not apply before being attached: %+v", record.ID, all)
		}
	}
	if _, err := svc.AttachSealToContracts(ctx, record.ID, []string{contract.ID}); err != nil {
		t.Fatalf("attach archive seal: %v", err)
	}
	all, attached, err := svc.SealsForContract(ctx, contract)
	if err != nil {
		t.Fatal(err)
	}
	found, linked := false, false
	for _, item := range all {
		if item.ID == record.ID {
			found = true
		}
	}
	for _, item := range attached {
		if item.ID == record.ID {
			linked = true
		}
	}
	if !found || !linked {
		t.Fatalf("attached archive seal %s missing from SealsForContract: all=%+v attached=%+v", record.ID, all, attached)
	}

	cleared, err := svc.ClearPartySeal(ctx, party.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cleared.SealAssetID != "" || cleared.SealSource != "" {
		t.Fatalf("clear did not disable the archive seal: %+v", cleared)
	}
	if _, err := svc.PartySealImage(ctx, party.ID); err == nil {
		t.Fatal("disabled seal should not be readable through the archive surface")
	}
}

func TestPartySignatureSealReuse(t *testing.T) {
	svc, _, _ := openService(t)
	svc.SetDataDir(t.TempDir())
	ctx := context.Background()
	party := mustParty(t, svc, "私章租户")
	contract := mustContract(t, svc, service.ContractInput{
		Title: "签名章复用合同", PartyBID: party.ID, Status: model.ContractDraft,
	})
	raw := testPNG(t, 120, 100)
	updated, err := svc.SavePartySignatureSeal(ctx, party.ID, raw, model.PartyAssetSourceLANEnroll)
	if err != nil {
		t.Fatalf("save signature seal: %v", err)
	}
	if updated.SignatureSealID == "" || updated.SignatureSealSource != model.PartyAssetSourceLANEnroll {
		t.Fatalf("signature seal not recorded: %+v", updated)
	}
	if _, err := svc.PartySignatureSealImage(ctx, party.ID); err != nil {
		t.Fatalf("read signature seal: %v", err)
	}
	reused, err := svc.ReusePartyArchiveSignature(ctx, contract.ID, party.ID, model.SignatureSourceArchiveSeal)
	if err != nil {
		t.Fatalf("reuse signature seal: %v", err)
	}
	if reused.Source != model.SignatureSourceArchiveSeal || reused.ContentSHA256 != "" {
		t.Fatalf("reused signature = %+v", reused)
	}
	again, err := svc.ReusePartyArchiveSignature(ctx, contract.ID, party.ID, model.SignatureSourceArchiveSeal)
	if err != nil || again.ID != reused.ID {
		t.Fatalf("reuse should be idempotent: %v %v", again.ID, err)
	}
	// Clearing the archive signature stamp disables future reuse but keeps
	// the already-reused contract row.
	if _, err := svc.ClearPartySignatureSeal(ctx, party.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReusePartyArchiveSignature(ctx, contract.ID, party.ID, model.SignatureSourceArchiveSeal); err == nil {
		t.Fatal("reuse after disable should fail")
	}
}
