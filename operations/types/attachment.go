package types

// AttachmentMeta is the v2 payload of GET /{enterprise_id}/attach_files/{id}:
// Gitee returns a short-lived signed download URL plus the download name, so
// the bytes can be fetched without another authenticated round trip.
type AttachmentMeta struct {
	URL  string `json:"url"`
	Name string `json:"name"`
}

// AttachmentURL is what get_enterprise_attachment_url returns: the signed link
// plus the metadata needed to decide how to consume it.
type AttachmentURL struct {
	EnterpriseID int    `json:"enterprise_id"`
	AttachmentID int    `json:"attachment_id"`
	Name         string `json:"name"`
	URL          string `json:"url"`
	Hint         string `json:"hint"`
}
