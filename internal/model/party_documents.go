package model

// Party document types (party_documents.doc_type). The set is a built-in
// enumeration: template bindings (party_a.doc.<type>) and the archive editor
// rely on stable keys, so extending it is a code change rather than user data.
const (
	PartyDocIDCard          = "id_card"
	PartyDocCreditCode      = "credit_code"
	PartyDocPassport        = "passport"
	PartyDocHKMoPermit      = "hk_mo_permit"
	PartyDocTWPermit        = "tw_permit"
	PartyDocResidencePermit = "residence_permit"
	PartyDocMilitaryID      = "military_id"
	PartyDocOther           = "other"
)

// partyDocTypeOrder is the display order used by pickers, template labels and
// sample data. The list also defines the valid enumeration.
var partyDocTypeOrder = []string{
	PartyDocIDCard,
	PartyDocCreditCode,
	PartyDocPassport,
	PartyDocHKMoPermit,
	PartyDocTWPermit,
	PartyDocResidencePermit,
	PartyDocMilitaryID,
	PartyDocOther,
}

var partyDocTypeLabels = map[string]string{
	PartyDocIDCard:          "居民身份证",
	PartyDocCreditCode:      "统一社会信用代码",
	PartyDocPassport:        "护照",
	PartyDocHKMoPermit:      "港澳居民来往内地通行证",
	PartyDocTWPermit:        "台湾居民来往大陆通行证",
	PartyDocResidencePermit: "外国人永久居留身份证",
	PartyDocMilitaryID:      "军官证 / 士兵证",
	PartyDocOther:           "其他证件",
}

// PartyDocument is one typed identity document of a party. A party owns zero
// or more documents; at most one is primary, and its number is mirrored into
// the legacy parties.id_number column for old callers.
type PartyDocument struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Number  string `json:"number"`
	Primary bool   `json:"primary"`
}

// PartyDocTypes returns the built-in document types in display order.
func PartyDocTypes() []string {
	out := make([]string, len(partyDocTypeOrder))
	copy(out, partyDocTypeOrder)
	return out
}

// IsPartyDocType reports whether docType is one of the built-in types.
func IsPartyDocType(docType string) bool {
	_, ok := partyDocTypeLabels[docType]
	return ok
}

// PartyDocTypeLabel returns the Chinese label for a document type. Unknown
// values are returned as-is so read paths never lose data.
func PartyDocTypeLabel(docType string) string {
	if label, ok := partyDocTypeLabels[docType]; ok {
		return label
	}
	return docType
}

// DefaultPartyDocType is the natural document type for one archive kind:
// natural persons use 居民身份证, organizations use 统一社会信用代码.
func DefaultPartyDocType(kind string) string {
	if kind == PartyOrganization {
		return PartyDocCreditCode
	}
	return PartyDocIDCard
}
