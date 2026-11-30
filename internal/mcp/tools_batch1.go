package mcp

// 第一批业务动词：模板导入、合同终止 / 续签、档案与房产的修改删除。
// 全部复用 /app/api/v1 的既有端点与服务层校验；连接器只做参数检查与
// 本机文件读取，不绕过写开关与变更记录。

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Tool names added by the first business-verb batch.
const (
	toolImportTemplate    = "tengshou_import_template"
	toolTerminateContract = "tengshou_terminate_contract"
	toolRenewContract     = "tengshou_renew_contract"
	toolUpdateParty       = "tengshou_update_party"
	toolDeleteParty       = "tengshou_delete_party"
	toolListAssets        = "tengshou_list_assets"
	toolGetAsset          = "tengshou_get_asset"
	toolUpdateAsset       = "tengshou_update_asset"
	toolDeleteAsset       = "tengshou_delete_asset"
)

const (
	// maxTemplateFileBytes mirrors service.maxTemplateSourceBytes (40MB); the
	// service re-checks the decoded payload, this bound only fails fast before
	// base64-encoding a large file into memory.
	maxTemplateFileBytes = 40 << 20
	// templateImportTimeout covers the server's 3-minute Word→PDF conversion
	// plus transfer overhead; every other tool keeps the 30s client timeout.
	templateImportTimeout = 4 * time.Minute
)

// batch1ToolDefinitions appends the first business-verb batch to the catalog.
func batch1ToolDefinitions() []toolDefinition {
	return []toolDefinition{
		readTool(toolListAssets, "查询资产档案",
			"查询资产档案（三方法律关系的第三方），可按名称 / 地址 / 房号搜索并分页；返回资产类型、房号、面积、启用状态、租赁状态与自定义字段 data。",
			objectSchema(map[string]any{
				"q":      stringProp("关键词（名称 / 地址 / 房号）"),
				"limit":  intProp("每页条数，1～500，默认 50"),
				"offset": intProp("偏移量，默认 0"),
			}, nil)),
		readTool(toolGetAsset, "读取资产档案",
			"读取单个资产档案：类型、名称、地址、房号、面积、备注、启用状态、租赁状态与自定义字段 data。",
			objectSchema(map[string]any{
				"id": stringProp("资产档案 id"),
			}, []string{"id"})),
		writeTool(toolImportTemplate, "导入合同模板",
			"从本机文件导入合同模板：.docx 由服务端转换（最长约 3 分钟），.pdf 直接解析；文件上限 40MB。同名模板自动生成新版本，返回 {item, usage, warnings}。写操作以 actor=tengshou-mcp 记入变更记录。",
			objectSchema(map[string]any{
				"file_path": stringProp("本机绝对路径（.docx 或 .pdf）；MCP 进程直接读取该文件，不经过客户端上传"),
				"name":      stringProp("模板显示名；省略时使用文件名"),
			}, []string{"file_path"})),
		destructiveTool(toolTerminateContract, "终止合同",
			"终止生效中的合同（提前退租 / 作废 / 其他），合同保留在台账并释放房产。必须由用户确认后以 confirm=true 调用，否则拒绝。写操作以 actor=tengshou-mcp 记入变更记录。",
			objectSchema(map[string]any{
				"contract_id":   stringProp("合同 id"),
				"terminated_on": dateProp("终止日期 YYYY-MM-DD，不能早于起租日"),
				"reason":        enumProp("提前退租", "作废", "其他", "终止原因"),
				"note":          stringProp("终止备注（可选）"),
				"confirm":       boolProp("必须显式为 true，表示用户已确认终止这份合同"),
			}, []string{"contract_id", "terminated_on", "reason", "confirm"})),
		writeTool(toolRenewContract, "续签合同",
			"基于源合同带出相对方、房产、模板、金额与动态字段，新建一份续签草稿（status 固定 draft，保留 source_contract_id 溯源）。可覆盖续签租期、金额、年度、名称并浅合并 data。新合同为草稿；源合同在草稿激活前不会被终止。写操作以 actor=tengshou-mcp 记入变更记录。",
			objectSchema(map[string]any{
				"contract_id":                 stringProp("源合同 id"),
				"lease_start":                 dateProp("续签起租日 YYYY-MM-DD（建议填写）"),
				"lease_end":                   dateProp("续签到期日 YYYY-MM-DD（建议填写）"),
				"amount":                      numberProp("续签金额（元），非负；省略沿用源合同"),
				"year":                        intProp("合同年度，例如 2027；省略沿用服务端草稿默认"),
				"title":                       stringProp("合同名称；省略沿用源合同"),
				"data":                        map[string]any{"type": "object", "additionalProperties": true, "description": "动态字段值，浅合并进续签草稿 data；键必须已在字段定义中"},
				"renewal_termination_confirm": boolProp("源合同需在新租期开始前提前结束时置 true，表示已确认按续签联动终止源合同"),
			}, []string{"contract_id"})),
		writeTool(toolUpdateParty, "修改档案",
			"修改既有档案：只覆盖调用方提供的字段，未提供的字段保持原值。data 浅合并，某个键显式传 null 时删除该键。写操作以 actor=tengshou-mcp 记入变更记录。",
			objectSchema(map[string]any{
				"id":        stringProp("相对方 id"),
				"kind":      enumProp("person", "organization", "个人或单位"),
				"name":      stringProp("姓名或单位名称"),
				"id_number": stringProp("身份证号 / 统一社会信用代码"),
				"phone":     stringProp("联系电话"),
				"address":   stringProp("联系地址"),
				"note":      stringProp("备注"),
				"data":      map[string]any{"type": "object", "additionalProperties": true, "description": "动态字段值，浅合并；值为 null 删除该键"},
			}, []string{"id"})),
		destructiveTool(toolDeleteParty, "删除档案",
			"删除未被合同引用的档案。被引用时服务端返回 in_use 原样透传，应改用停用 / 改名。必须由用户确认后以 confirm=true 调用，否则拒绝。写操作以 actor=tengshou-mcp 记入变更记录。",
			objectSchema(map[string]any{
				"id":      stringProp("相对方 id"),
				"confirm": boolProp("必须显式为 true，表示用户已确认删除这份档案"),
			}, []string{"id", "confirm"})),
		writeTool(toolUpdateAsset, "修改资产档案",
			"修改既有资产档案：只覆盖调用方提供的字段，未提供的字段保持原值。area_sqm 显式传 null 表示清除面积；enabled 控制启用 / 停用；data 为自定义资产字段（键必须已在字段定义中，值为 null 删除该键）。写操作以 actor=tengshou-mcp 记入变更记录。",
			objectSchema(map[string]any{
				"id":         stringProp("资产档案 id"),
				"asset_type": enumProp("house", "资产类型；目前只支持房产"),
				"name":       stringProp("名称"),
				"address":    stringProp("地址"),
				"room_no":    stringProp("房号"),
				"area_sqm":   map[string]any{"type": []string{"number", "null"}, "description": "建筑面积（㎡）；显式传 null 表示清除，省略保持原值"},
				"note":       stringProp("备注"),
				"data":       map[string]any{"type": "object", "additionalProperties": true, "description": "自定义资产字段值，键必须已在字段定义中；值为 null 删除该键"},
				"enabled":    boolProp("是否启用（停用的房产不参与新建合同选择）"),
			}, []string{"id"})),
		destructiveTool(toolDeleteAsset, "删除资产档案",
			"删除未被合同引用的资产档案。被引用时服务端返回 in_use 原样透传，应改用停用。必须由用户确认后以 confirm=true 调用，否则拒绝。写操作以 actor=tengshou-mcp 记入变更记录。",
			objectSchema(map[string]any{
				"id":      stringProp("资产档案 id"),
				"confirm": boolProp("必须显式为 true，表示用户已确认删除这份资产档案"),
			}, []string{"id", "confirm"})),
	}
}

type importTemplateArgs struct {
	FilePath string `json:"file_path"`
	Name     string `json:"name"`
}

func (s *Server) toolImportTemplate(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in importTemplateArgs
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	path := strings.TrimSpace(in.FilePath)
	if path == "" {
		return nil, fmt.Errorf("file_path 不能为空")
	}
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("file_path 必须是本机绝对路径（收到 %q）", path)
	}
	switch ext := strings.ToLower(filepath.Ext(path)); ext {
	case ".docx", ".pdf":
	default:
		return nil, fmt.Errorf("只支持 .docx 或 .pdf 模板文件（收到 %q）；旧版 .doc 请先用 Word / WPS 另存为 .docx", ext)
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("模板文件不存在：%s", path)
		}
		return nil, fmt.Errorf("读取模板文件信息失败：%w", err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("file_path 指向目录，不是模板文件：%s", path)
	}
	if info.Size() == 0 {
		return nil, fmt.Errorf("模板文件为空：%s", path)
	}
	if info.Size() > maxTemplateFileBytes {
		return nil, fmt.Errorf("模板文件过大（%.1f MB），请压缩到 40MB 以内", float64(info.Size())/(1<<20))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取模板文件失败：%w", err)
	}
	payload := map[string]any{
		"name":        strings.TrimSpace(in.Name),
		"file_name":   filepath.Base(path),
		"file_base64": base64.StdEncoding.EncodeToString(data),
	}
	return s.api.PostWithTimeout(ctx, "/app/api/v1/templates/import", payload, templateImportTimeout)
}

type terminateContractArgs struct {
	ContractID   string `json:"contract_id"`
	TerminatedOn string `json:"terminated_on"`
	Reason       string `json:"reason"`
	Note         string `json:"note"`
	Confirm      bool   `json:"confirm"`
}

func (s *Server) toolTerminateContract(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in terminateContractArgs
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	contractID := strings.TrimSpace(in.ContractID)
	if contractID == "" {
		return nil, fmt.Errorf("contract_id 不能为空")
	}
	if !in.Confirm {
		return nil, fmt.Errorf("终止合同是破坏性操作，需要人工确认：请让用户确认后以 confirm=true 重试")
	}
	payload := map[string]any{
		"terminated_on": strings.TrimSpace(in.TerminatedOn),
		"reason":        strings.TrimSpace(in.Reason),
		"note":          strings.TrimSpace(in.Note),
	}
	return s.api.Post(ctx, "/app/api/v1/contracts/"+url.PathEscape(contractID)+"/terminate", payload)
}

type renewContractArgs struct {
	ContractID                string         `json:"contract_id"`
	LeaseStart                *string        `json:"lease_start"`
	LeaseEnd                  *string        `json:"lease_end"`
	Amount                    *float64       `json:"amount"`
	Year                      *int           `json:"year"`
	Title                     *string        `json:"title"`
	Data                      map[string]any `json:"data"`
	RenewalTerminationConfirm bool           `json:"renewal_termination_confirm"`
}

func (s *Server) toolRenewContract(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in renewContractArgs
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	contractID := strings.TrimSpace(in.ContractID)
	if contractID == "" {
		return nil, fmt.Errorf("contract_id 不能为空")
	}
	raw, err := s.api.Get(ctx, "/app/api/v1/contracts/"+url.PathEscape(contractID)+"/renewal-draft", nil)
	if err != nil {
		return nil, fmt.Errorf("读取续签草稿失败：%w", err)
	}
	var draft struct {
		Input map[string]any `json:"input"`
	}
	if err := json.Unmarshal(raw, &draft); err != nil {
		return nil, fmt.Errorf("解析续签草稿失败：%w", err)
	}
	if draft.Input == nil {
		return nil, fmt.Errorf("续签草稿缺少 input 字段，无法创建续签合同")
	}
	if in.LeaseStart != nil {
		draft.Input["lease_start"] = strings.TrimSpace(*in.LeaseStart)
	}
	if in.LeaseEnd != nil {
		draft.Input["lease_end"] = strings.TrimSpace(*in.LeaseEnd)
	}
	if in.Amount != nil {
		draft.Input["amount"] = *in.Amount
	}
	if in.Year != nil {
		draft.Input["year"] = *in.Year
	}
	if in.Title != nil {
		draft.Input["title"] = strings.TrimSpace(*in.Title)
	}
	if in.Data != nil {
		merged := map[string]any{}
		if existing, ok := draft.Input["data"].(map[string]any); ok {
			for key, value := range existing {
				merged[key] = value
			}
		}
		for key, value := range in.Data {
			merged[key] = value
		}
		draft.Input["data"] = merged
	}
	// 续签只产生草稿；激活与签名仍由人在桌面应用完成。
	draft.Input["status"] = "draft"
	if in.RenewalTerminationConfirm {
		draft.Input["renewal_termination_confirm"] = true
	}
	return s.api.Post(ctx, "/app/api/v1/contracts", draft.Input)
}

// partyWire decodes the app GET response; only the editable fields matter.
type partyWire struct {
	ID       string         `json:"id"`
	Kind     string         `json:"kind"`
	Name     string         `json:"name"`
	IDNumber string         `json:"id_number"`
	Phone    string         `json:"phone"`
	Address  string         `json:"address"`
	Note     string         `json:"note"`
	Data     map[string]any `json:"data"`
}

type updatePartyArgs struct {
	ID       string         `json:"id"`
	Kind     *string        `json:"kind"`
	Name     *string        `json:"name"`
	IDNumber *string        `json:"id_number"`
	Phone    *string        `json:"phone"`
	Address  *string        `json:"address"`
	Note     *string        `json:"note"`
	Data     map[string]any `json:"data"`
}

func (s *Server) toolUpdateParty(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in updatePartyArgs
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, fmt.Errorf("id 不能为空")
	}
	raw, err := s.api.Get(ctx, "/app/api/v1/parties/"+url.PathEscape(id), nil)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
			return nil, fmt.Errorf("相对方不存在：%s", id)
		}
		return nil, fmt.Errorf("读取档案失败：%w", err)
	}
	var existing partyWire
	if err := json.Unmarshal(raw, &existing); err != nil {
		return nil, fmt.Errorf("解析档案失败：%w", err)
	}
	// 服务层会用提交值整体覆盖核心字段，因此未提供的字段必须回填原值。
	payload := map[string]any{
		"kind":      existing.Kind,
		"name":      existing.Name,
		"id_number": existing.IDNumber,
		"phone":     existing.Phone,
		"address":   existing.Address,
		"note":      existing.Note,
	}
	if in.Kind != nil {
		payload["kind"] = strings.TrimSpace(*in.Kind)
	}
	if in.Name != nil {
		payload["name"] = strings.TrimSpace(*in.Name)
	}
	if in.IDNumber != nil {
		payload["id_number"] = strings.TrimSpace(*in.IDNumber)
	}
	if in.Phone != nil {
		payload["phone"] = strings.TrimSpace(*in.Phone)
	}
	if in.Address != nil {
		payload["address"] = strings.TrimSpace(*in.Address)
	}
	if in.Note != nil {
		payload["note"] = strings.TrimSpace(*in.Note)
	}
	if in.Data != nil {
		// 服务层在既有 data 上浅合并；值为 null 的键会被删除。
		payload["data"] = in.Data
	}
	return s.api.Put(ctx, "/app/api/v1/parties/"+url.PathEscape(id), payload)
}

// assetWire decodes the app GET response; area_sqm is optional.
type assetWire struct {
	AssetType string         `json:"asset_type"`
	Name      string         `json:"name"`
	Address   string         `json:"address"`
	RoomNo    string         `json:"room_no"`
	AreaSqm   *float64       `json:"area_sqm"`
	Note      string         `json:"note"`
	Data      map[string]any `json:"data"`
	Enabled   bool           `json:"enabled"`
}

type updateAssetArgs struct {
	ID        string          `json:"id"`
	AssetType *string         `json:"asset_type"`
	Name      *string         `json:"name"`
	Address   *string         `json:"address"`
	RoomNo    *string         `json:"room_no"`
	AreaSqm   json.RawMessage `json:"area_sqm"`
	Note      *string         `json:"note"`
	Data      map[string]any  `json:"data"`
	Enabled   *bool           `json:"enabled"`
}

func (s *Server) toolUpdateAsset(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in updateAssetArgs
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, fmt.Errorf("id 不能为空")
	}
	raw, err := s.api.Get(ctx, "/app/api/v1/assets/"+url.PathEscape(id), nil)
	if err != nil {
		return nil, err
	}
	var existing assetWire
	if err := json.Unmarshal(raw, &existing); err != nil {
		return nil, fmt.Errorf("解析资产档案失败：%w", err)
	}
	// 服务层在更新时总会写回名称 / 地址 / 房号 / 备注并清空未提交的面积，
	// 所以未提供的字段必须回填原值。
	payload := map[string]any{
		"asset_type": existing.AssetType,
		"name":       existing.Name,
		"address":    existing.Address,
		"room_no":    existing.RoomNo,
		"area_sqm":   existing.AreaSqm,
		"note":       existing.Note,
		"enabled":    existing.Enabled,
	}
	if in.AssetType != nil {
		payload["asset_type"] = strings.TrimSpace(*in.AssetType)
	}
	if in.Name != nil {
		payload["name"] = strings.TrimSpace(*in.Name)
	}
	if in.Address != nil {
		payload["address"] = strings.TrimSpace(*in.Address)
	}
	if in.RoomNo != nil {
		payload["room_no"] = strings.TrimSpace(*in.RoomNo)
	}
	if in.Note != nil {
		payload["note"] = strings.TrimSpace(*in.Note)
	}
	if in.Enabled != nil {
		payload["enabled"] = *in.Enabled
	}
	if in.Data != nil {
		// 服务层在既有 data 上浅合并；值为 null 的键会被删除。未提供的
		// data 不回传，避免把已归档字段的旧键重新提交成未知键。
		payload["data"] = in.Data
	}
	if area := bytes.TrimSpace(in.AreaSqm); len(area) > 0 {
		if bytes.Equal(area, []byte("null")) {
			payload["area_sqm"] = nil
		} else {
			var value float64
			if err := json.Unmarshal(area, &value); err != nil {
				return nil, fmt.Errorf("area_sqm 必须是数字或 null：%w", err)
			}
			payload["area_sqm"] = value
		}
	}
	return s.api.Put(ctx, "/app/api/v1/assets/"+url.PathEscape(id), payload)
}

type deleteConfirmArgs struct {
	ID      string `json:"id"`
	Confirm bool   `json:"confirm"`
}

func (s *Server) toolDeleteParty(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	id, err := requiredDeleteConfirm(args, "相对方")
	if err != nil {
		return nil, err
	}
	return s.api.Delete(ctx, "/app/api/v1/parties/"+url.PathEscape(id))
}

func (s *Server) toolDeleteAsset(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	id, err := requiredDeleteConfirm(args, "资产档案")
	if err != nil {
		return nil, err
	}
	return s.api.Delete(ctx, "/app/api/v1/assets/"+url.PathEscape(id))
}

func requiredDeleteConfirm(args json.RawMessage, label string) (string, error) {
	var in deleteConfirmArgs
	if err := decodeArgs(args, &in); err != nil {
		return "", err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return "", fmt.Errorf("id 不能为空")
	}
	if !in.Confirm {
		return "", fmt.Errorf("删除%s是破坏性操作，需要人工确认：请让用户确认后以 confirm=true 重试", label)
	}
	return id, nil
}

type listAssetsArgs struct {
	Query  string `json:"q"`
	Limit  int    `json:"limit"`
	Offset int    `json:"offset"`
}

func (s *Server) toolListAssets(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in listAssetsArgs
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	q, err := listQuery(in.Query, in.Limit, in.Offset)
	if err != nil {
		return nil, err
	}
	return s.api.Get(ctx, "/app/api/v1/assets", q)
}
