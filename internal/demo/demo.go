package demo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/LuSrackhall/tengshou/internal/app"
	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/pdfdoc"
	"github.com/LuSrackhall/tengshou/internal/service"
)

//go:embed assets/contract_basic.html
var assets embed.FS

// Result summarizes a generated demo.
type Result struct {
	Contract           model.Contract
	HistoricalContract model.Contract
	PartyA             model.Party
	PartyB             model.Party
	Signature          model.Signature
	Seal               model.Seal
	Template           model.Template
	Document           model.OutputDocument
	Fields             []model.FieldDefinition
	Assets             []model.Asset
	PDFPath            string
	FontPath           string
}

// ResetDataDir clears an existing demo data directory so a fresh seed can run
// against the same path. Only files created by the demo layout are removed;
// journal.md and user-imported templates are preserved.
func ResetDataDir(dataDir string) error {
	root, err := filepath.Abs(dataDir)
	if err != nil {
		return err
	}
	// A database file is the marker of an initialized data dir; fail closed
	// otherwise so a mistyped path cannot delete arbitrary files.
	if _, err := os.Stat(filepath.Join(root, "tengshou.db")); err != nil {
		return fmt.Errorf("未找到示例数据目录的数据库文件 %s: %w", filepath.Join(root, "tengshou.db"), err)
	}
	for _, name := range []string{
		"tengshou.db", "tengshou.db-wal", "tengshou.db-shm", "config.json",
		"assets", "outputs", "backups", "logs", "fonts",
	} {
		if err := os.RemoveAll(filepath.Join(root, filepath.FromSlash(name))); err != nil {
			return fmt.Errorf("清理示例数据目录 %s: %w", name, err)
		}
	}
	// Templates are recreated by Seed; keep any user-imported templates.
	if err := os.Remove(filepath.Join(root, "templates", "contract_basic.html")); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("清理示例模板: %w", err)
	}
	return nil
}

// Run seeds the demo dataset entirely through the product's own service layer
// and renders the sample contract PDF. It is idempotent: records are matched
// by contract number and archive name.
func Run(ctx context.Context, a *app.App, now time.Time) (Result, error) {
	gen, err := a.Generator()
	if err != nil {
		return Result{}, err
	}
	res, err := Seed(ctx, a, now)
	if err != nil {
		return Result{}, err
	}
	allSeals, contractSeals, err := a.Service.SealsForContract(ctx, res.Contract)
	if err != nil {
		return Result{}, err
	}
	data := pdfdoc.TemplateData{
		Contract:      res.Contract,
		PartyA:        &res.PartyA,
		PartyB:        &res.PartyB,
		Signatures:    []model.Signature{res.Signature},
		Seals:         allSeals,
		ContractSeals: contractSeals,
		Data:          res.Contract.Data,
		Now:           now,
	}
	outName := fmt.Sprintf("%s-%s.pdf", res.Contract.ID, now.Format("20060102-150405"))
	outPath := filepath.Join(a.Paths.Outputs, outName)
	rendered, err := gen.RenderFile(res.Template.HTML, data, a.Paths.Root, res.Contract.Title, outPath)
	if err != nil {
		return Result{}, err
	}
	document := model.OutputDocument{
		ID:              "demo-document-1",
		ContractID:      res.Contract.ID,
		TemplateID:      res.Template.ID,
		TemplateVersion: res.Template.Version,
		FilePath:        filepath.ToSlash(filepath.Join("outputs", outName)),
		SHA256:          rendered.SHA256,
		PageCount:       rendered.PageCount,
		CreatedAt:       now,
	}
	if err := a.Store.PutOutputDocument(ctx, &document); err != nil {
		return Result{}, err
	}
	res.Document = document
	res.PDFPath = outPath
	res.FontPath = rendered.FontPath
	return res, nil
}

// Seed creates the demo dataset without rendering the sample PDF. Run calls it
// and the font-independent regression tests exercise it directly.
func Seed(ctx context.Context, a *app.App, now time.Time) (Result, error) {
	paths := a.Paths
	if err := paths.EnsureDirs(); err != nil {
		return Result{}, err
	}
	templateHTML, err := assets.ReadFile("assets/contract_basic.html")
	if err != nil {
		return Result{}, err
	}
	userTemplate := filepath.Join(paths.Templates, "contract_basic.html")
	if _, err := os.Stat(userTemplate); os.IsNotExist(err) {
		if err := os.WriteFile(userTemplate, templateHTML, 0o600); err != nil {
			return Result{}, err
		}
	}

	svc := a.Service
	createdFields := []model.FieldDefinition{}
	fieldInputs := append(DemoFieldInputs(), demoPartyFieldInputs()...)
	fieldInputs = append(fieldInputs, DemoAssetFieldInputs()...)
	for _, in := range fieldInputs {
		field, err := ensureField(ctx, svc, in)
		if err != nil {
			return Result{}, err
		}
		createdFields = append(createdFields, field)
	}

	partyA, err := upsertParty(ctx, svc, service.PartyInput{
		Kind:   model.PartyOrganization,
		Name:   "幸福村股份经济合作社",
		IsSelf: true,
		Data: map[string]any{
			"address":              "幸福村村民委员会办公楼",
			"legal_representative": "李国强",
			"contact_phone":        "13800000001",
		},
	})
	if err != nil {
		return Result{}, err
	}
	partyB, err := upsertParty(ctx, svc, service.PartyInput{
		Kind:     model.PartyPerson,
		Name:     "张三",
		IDNumber: "11010119900101001X",
		Data: map[string]any{
			"phone":             "13800000002",
			"address":           "幸福村 3 组 12 号",
			"emergency_contact": "李四 13800000003",
		},
	})
	if err != nil {
		return Result{}, err
	}

	assetIDs := [2]string{}
	assetsOut := make([]model.Asset, 0, 2)
	for i, in := range DemoAssetInputs() {
		asset, err := upsertAsset(ctx, a, in)
		if err != nil {
			return Result{}, err
		}
		assetIDs[i] = asset.ID
		assetsOut = append(assetsOut, asset)
	}

	sigRel := filepath.ToSlash(filepath.Join("assets", "signatures", "demo-signature.png"))
	sigPath := filepath.Join(paths.Root, filepath.FromSlash(sigRel))
	sigSHA, sigW, sigH, err := ensureSignature(sigPath)
	if err != nil {
		return Result{}, err
	}
	signature := model.Signature{
		ID:         "demo-signature-1",
		PartyID:    partyB.ID,
		SignerName: partyB.Name,
		AssetPath:  sigRel,
		SHA256:     sigSHA,
		WidthPx:    sigW,
		HeightPx:   sigH,
		CapturedAt: now,
		CreatedAt:  now,
	}
	if err := a.Store.PutSignature(ctx, &signature); err != nil {
		return Result{}, err
	}

	sealRel := filepath.ToSlash(filepath.Join("assets", "seals", "demo-seal.png"))
	sealPath := filepath.Join(paths.Root, filepath.FromSlash(sealRel))
	sealSHA, sealW, sealH, err := ensureSeal(sealPath)
	if err != nil {
		return Result{}, err
	}
	seal := model.Seal{
		ID:        "demo-seal-1",
		PartyID:   partyA.ID,
		Name:      "幸福村股份经济合作社公章（示例）",
		AssetPath: sealRel,
		SHA256:    sealSHA,
		MIME:      "image/png",
		WidthPx:   sealW,
		HeightPx:  sealH,
		Note:      "示例公章图片，仅用于演示图片落位",
		CreatedAt: now,
	}
	if err := a.Store.PutSeal(ctx, &seal); err != nil {
		return Result{}, err
	}

	template := model.Template{
		ID:        "demo-template-basic",
		Name:      "房屋租赁合同（示例）",
		Version:   1,
		HTML:      string(templateHTML),
		Variables: pdfdoc.ExtractVariables(string(templateHTML)),
		IsActive:  true,
	}
	if err := a.Store.PutTemplate(ctx, &template); err != nil {
		return Result{}, err
	}

	mainInput, historicalInput := DemoContractInputs(template.ID, partyA.ID, partyB.ID, sigRel, assetIDs)
	contract, _, err := upsertContract(ctx, svc, mainInput)
	if err != nil {
		return Result{}, err
	}
	historical, _, err := upsertContract(ctx, svc, historicalInput)
	if err != nil {
		return Result{}, err
	}

	if _, err := a.Store.AttachSeal(ctx, seal.ID, []string{contract.ID}, now); err != nil {
		return Result{}, err
	}
	return Result{
		Contract:           contract,
		HistoricalContract: historical,
		PartyA:             partyA,
		PartyB:             partyB,
		Signature:          signature,
		Seal:               seal,
		Template:           template,
		Fields:             createdFields,
		Assets:             assetsOut,
	}, nil
}

// DemoFieldInputs returns the contract dynamic field definitions shared by Run
// and the seed regression tests. The signature field stays an image field
// outside the ledger.
func DemoFieldInputs() []service.FieldInput {
	return []service.FieldInput{
		fieldInput(model.FieldEntityContract, "address", "房屋地址", model.FieldTypeText, "租赁房屋的坐落位置"),
		fieldInput(model.FieldEntityContract, "area_sqm", "平方数", model.FieldTypeNumber, "建筑面积（平方米）"),
		fieldInput(model.FieldEntityContract, "usage", "用途", model.FieldTypeText, "房屋用途"),
		fieldInput(model.FieldEntityContract, "pay_method", "付款方式", model.FieldTypeLongText, "租金支付周期与方式"),
		fieldInput(model.FieldEntityContract, "clause_1", "第一条", model.FieldTypeLongText, "租赁期限条款正文"),
		fieldInput(model.FieldEntityContract, "clause_2", "第二条", model.FieldTypeLongText, "房屋使用与维修条款正文"),
		fieldInput(model.FieldEntityContract, "clause_3", "第三条", model.FieldTypeLongText, "费用承担条款正文"),
		fieldInput(model.FieldEntityContract, "clause_4", "第四条", model.FieldTypeLongText, "违约责任条款正文"),
		imageFieldInput(model.FieldEntityContract, "signature", "签名图片", "assets/signatures/demo-signature.png"),
	}
}

func demoPartyFieldInputs() []service.FieldInput {
	return []service.FieldInput{
		fieldInput(model.FieldEntityParty, "legal_representative", "法定代表人", model.FieldTypeText, ""),
		fieldInput(model.FieldEntityParty, "contact_phone", "联系电话", model.FieldTypeText, ""),
		fieldInput(model.FieldEntityParty, "emergency_contact", "紧急联系人", model.FieldTypeText, ""),
	}
}

// DemoAssetFieldInputs returns the asset dynamic field definitions shared by
// Run and the seed regression tests. The migration already defines address
// and area_sqm; usage is added here and must exist before SaveAsset.
func DemoAssetFieldInputs() []service.FieldInput {
	return []service.FieldInput{
		fieldInput(model.FieldEntityAsset, "address", "地址", model.FieldTypeText, "房屋坐落位置"),
		fieldInput(model.FieldEntityAsset, "area_sqm", "面积（㎡）", model.FieldTypeNumber, "建筑面积（平方米）"),
		fieldInput(model.FieldEntityAsset, "usage", "用途", model.FieldTypeText, "房屋用途"),
	}
}

// DemoAssetInputs returns the two seed asset archives used by Run, in contract
// order: index 0 belongs to DEMO-2026-001, index 1 to DEMO-2025-001.
func DemoAssetInputs() []service.AssetInput {
	scheme := model.RentSchemeNaturalMonth
	enabled := true
	monthlyRents := []float64{1200, 1000}
	return []service.AssetInput{
		{
			AssetType:   model.AssetTypeHouse,
			Name:        "幸福村 3 组 12 号",
			Data:        map[string]any{"address": "幸福村 3 组 12 号", "area_sqm": 120, "usage": "居住"},
			Enabled:     &enabled,
			RentScheme:  &scheme,
			MonthlyRent: &monthlyRents[0],
		},
		{
			AssetType:   model.AssetTypeHouse,
			Name:        "幸福村 2 组 8 号",
			Data:        map[string]any{"address": "幸福村 2 组 8 号", "area_sqm": 96, "usage": "居住"},
			Enabled:     &enabled,
			RentScheme:  &scheme,
			MonthlyRent: &monthlyRents[1],
		},
	}
}

// DemoContractInputs returns the two seed contract payloads used by Run.
func DemoContractInputs(templateID, partyAID, partyBID, signatureAssetPath string, assetIDs [2]string) (service.ContractInput, service.ContractInput) {
	mainInput := service.ContractInput{
		ContractNo: "DEMO-2026-001",
		Year:       2026,
		Title:      "幸福村 3 组 12 号房屋租赁合同",
		TemplateID: templateID,
		PartyAID:   partyAID,
		PartyBID:   partyBID,
		AssetID:    assetIDs[0],
		Status:     model.ContractActive,
		SignedOn:   "2026-11-22",
		LeaseStart: "2026-12-01",
		LeaseEnd:   "2027-11-30",
		Amount:     1200,
		Deposit:    2400,
		Data: map[string]any{
			"type":       "房屋租赁",
			"address":    "幸福村 3 组 12 号",
			"area_sqm":   120,
			"usage":      "居住",
			"pay_method": "按季度支付，每季度首月 5 日前付清",
			"clause_1":   "甲方将位于幸福村 3 组 12 号的房屋出租给乙方居住使用，租赁期限自 2026 年 12 月 1 日起至 2027 年 11 月 30 日止。租赁期满，乙方享有同等条件下的优先承租权。",
			"clause_2":   "乙方应爱护房屋及附属设施，不得擅自改变房屋结构。因乙方使用不当造成损坏的，由乙方负责修复或赔偿。乙方需要装修的，应事先取得甲方书面同意。",
			"clause_3":   "租赁期间的水费、电费、燃气费、网络费等由乙方承担；房屋本体及原有设施的维修费用由甲方承担。双方应本着诚实信用原则履行本合同。",
			"clause_4":   "任何一方违反本合同约定，应当承担违约责任并赔偿对方因此遭受的损失。本合同未尽事宜，双方可另行协商签订补充协议，补充协议与本合同具有同等法律效力。",
			"signature":  signatureAssetPath,
		},
		Source: "demo",
	}
	historicalInput := service.ContractInput{
		ContractNo: "DEMO-2025-001",
		Year:       2025,
		Title:      "幸福村 2 组 8 号房屋租赁合同（2025 年）",
		TemplateID: templateID,
		PartyAID:   partyAID,
		PartyBID:   partyBID,
		AssetID:    assetIDs[1],
		Status:     model.ContractActive,
		SignedOn:   "2025-01-05",
		LeaseStart: "2025-01-10",
		LeaseEnd:   "2025-12-31",
		Amount:     1000,
		Data: map[string]any{
			"type":     "房屋租赁",
			"address":  "幸福村 2 组 8 号",
			"area_sqm": 96,
			"usage":    "居住",
		},
		Source: "demo",
	}
	return mainInput, historicalInput
}

func fieldInput(entity, key, label, fieldType, note string) service.FieldInput {
	inLedger := true
	inTemplate := true
	return service.FieldInput{
		Entity:     entity,
		Key:        key,
		Label:      label,
		Type:       fieldType,
		InLedger:   &inLedger,
		InTemplate: &inTemplate,
		Note:       &note,
	}
}

func imageFieldInput(entity, key, label, note string) service.FieldInput {
	inLedger := false
	inTemplate := true
	return service.FieldInput{
		Entity:     entity,
		Key:        key,
		Label:      label,
		Type:       model.FieldTypeImage,
		InLedger:   &inLedger,
		InTemplate: &inTemplate,
		Note:       &note,
	}
}

func ensureField(ctx context.Context, svc *service.Service, in service.FieldInput) (model.FieldDefinition, error) {
	fields, err := svc.ListFields(ctx, in.Entity, true)
	if err != nil {
		return model.FieldDefinition{}, err
	}
	for _, field := range fields {
		if field.Key == in.Key {
			return field, nil
		}
	}
	return svc.CreateField(ctx, in)
}

func upsertParty(ctx context.Context, svc *service.Service, in service.PartyInput) (model.Party, error) {
	list, err := svc.ListParties(ctx, model.ListFilter{Limit: 50, Query: in.Name})
	if err != nil {
		return model.Party{}, err
	}
	for _, party := range list.Items {
		if party.Name == in.Name {
			in.ID = party.ID
			// 重跑 demo 命中同名档案时保留用户既有证件列表（demo 的甲方
			// PartyInput 不带 Documents/IDNumber，不然 SaveParty 会清空）。
			if in.Documents == nil && strings.TrimSpace(in.IDNumber) == "" && len(party.Documents) > 0 {
				docs := make([]service.PartyDocumentInput, 0, len(party.Documents))
				for _, doc := range party.Documents {
					docs = append(docs, service.PartyDocumentInput{
						ID:      doc.ID,
						Type:    doc.Type,
						Number:  doc.Number,
						Primary: doc.Primary,
					})
				}
				in.Documents = docs
			}
			break
		}
	}
	party, _, err := svc.SaveParty(ctx, in)
	return party, err
}

func upsertContract(ctx context.Context, svc *service.Service, in service.ContractInput) (model.Contract, []string, error) {
	list, err := svc.ListContracts(ctx, model.ListFilter{Limit: 50, Query: in.ContractNo})
	if err != nil {
		return model.Contract{}, nil, err
	}
	for _, contract := range list.Items {
		if contract.ContractNo == in.ContractNo {
			in.ID = contract.ID
			break
		}
	}
	return svc.SaveContract(ctx, in)
}

func upsertAsset(ctx context.Context, a *app.App, in service.AssetInput) (model.Asset, error) {
	matches, err := a.Reader.FindAssetsByName(ctx, in.Name)
	if err != nil {
		return model.Asset{}, err
	}
	if len(matches) > 0 {
		in.ID = matches[0].ID
	}
	asset, _, err := a.Service.SaveAsset(ctx, in)
	return asset, err
}

// ensureSignature writes a generated handwritten-style signature PNG if it
// does not exist and returns its digest and dimensions.
func ensureSignature(path string) (string, int, int, error) {
	if raw, err := os.ReadFile(path); err == nil {
		img, err := png.Decode(bytes.NewReader(raw))
		if err == nil {
			sum := sha256.Sum256(raw)
			b := img.Bounds()
			return hex.EncodeToString(sum[:]), b.Dx(), b.Dy(), nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", 0, 0, err
	}
	const w, h = 480, 160
	mask := image.NewAlpha(image.Rect(0, 0, w, h))
	stroke(mask, []point{{40, 105}, {90, 45}, {140, 120}, {190, 60}, {240, 110}}, 3.2)
	stroke(mask, []point{{210, 55}, {250, 125}, {300, 50}, {350, 115}, {410, 70}}, 3.0)
	stroke(mask, []point{{70, 135}, {180, 128}, {300, 136}, {420, 130}}, 1.6)

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	ink := image.NewUniform(color.RGBA{24, 32, 64, 255})
	draw.DrawMask(img, img.Bounds(), ink, image.Point{}, mask, image.Point{}, draw.Over)

	f, err := os.Create(path)
	if err != nil {
		return "", 0, 0, err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return "", 0, 0, err
	}
	if err := f.Close(); err != nil {
		return "", 0, 0, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", 0, 0, err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), w, h, nil
}

type point struct{ x, y float64 }

// ensureSeal writes a generated red circular stamp if it does not exist and
// returns its digest and dimensions. It is only a demo picture; real seals are
// imported through the app.
func ensureSeal(path string) (string, int, int, error) {
	if raw, err := os.ReadFile(path); err == nil {
		img, err := png.Decode(bytes.NewReader(raw))
		if err == nil {
			sum := sha256.Sum256(raw)
			b := img.Bounds()
			return hex.EncodeToString(sum[:]), b.Dx(), b.Dy(), nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", 0, 0, err
	}
	const size = 420
	const center = size / 2.0
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	ink := color.NRGBA{0xC0, 0x39, 0x2B, 0xFF}
	star := starPolygon(center, center, 58, 24)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			d := math.Hypot(float64(x)-center, float64(y)-center)
			a := math.Max(bandAlpha(d, 178, 192), bandAlpha(d, 146, 151))
			if pointInPolygon(float64(x)+0.5, float64(y)+0.5, star) {
				a = 1
			}
			if a <= 0 {
				continue
			}
			img.SetNRGBA(x, y, color.NRGBA{ink.R, ink.G, ink.B, uint8(255 * math.Min(1, a))})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return "", 0, 0, err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return "", 0, 0, err
	}
	if err := f.Close(); err != nil {
		return "", 0, 0, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", 0, 0, err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), size, size, nil
}

// bandAlpha is a one-pixel anti-aliased ring between inner and outer radius.
func bandAlpha(d, inner, outer float64) float64 {
	if d < inner-1 || d > outer+1 {
		return 0
	}
	if d >= inner && d <= outer {
		return 1
	}
	if d < inner {
		return inner - d
	}
	return d - outer
}

func starPolygon(cx, cy, outer, inner float64) []point {
	pts := make([]point, 0, 10)
	for i := 0; i < 10; i++ {
		radius := outer
		if i%2 == 1 {
			radius = inner
		}
		angle := -math.Pi/2 + float64(i)*math.Pi/5
		pts = append(pts, point{cx + radius*math.Cos(angle), cy + radius*math.Sin(angle)})
	}
	return pts
}

func pointInPolygon(x, y float64, poly []point) bool {
	inside := false
	j := len(poly) - 1
	for i := 0; i < len(poly); i++ {
		pi, pj := poly[i], poly[j]
		if (pi.y > y) != (pj.y > y) &&
			x < (pj.x-pi.x)*(y-pi.y)/(pj.y-pi.y)+pi.x {
			inside = !inside
		}
		j = i
	}
	return inside
}

// stroke stamps a soft round brush along a sampled polyline.
func stroke(mask *image.Alpha, pts []point, radius float64) {
	for i := 0; i < len(pts)-1; i++ {
		p0, p1 := pts[i], pts[i+1]
		dist := math.Hypot(p1.x-p0.x, p1.y-p0.y)
		steps := int(dist/0.8) + 1
		for s := 0; s <= steps; s++ {
			t := float64(s) / float64(steps)
			cx := p0.x + (p1.x-p0.x)*t
			cy := p0.y + (p1.y-p0.y)*t
			stampDisc(mask, cx, cy, radius)
		}
	}
}

func stampDisc(mask *image.Alpha, cx, cy, radius float64) {
	x0, x1 := int(cx-radius-1), int(cx+radius+2)
	y0, y1 := int(cy-radius-1), int(cy+radius+2)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if !(image.Point{x, y}).In(mask.Bounds()) {
				continue
			}
			d := math.Hypot(float64(x)-cx, float64(y)-cy)
			if d > radius {
				continue
			}
			alpha := uint8(255 * math.Min(1, (radius-d)/0.9))
			i := mask.PixOffset(x, y)
			if alpha > mask.Pix[i] {
				mask.Pix[i] = alpha
			}
		}
	}
}
