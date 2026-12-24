package customize

import (
	"strings"
	"testing"
)

func TestGetIssueTypeCustomFieldsDescriptionDocumentsStructure(t *testing.T) {
	description := GetIssueTypeCustomFieldsTool.Description
	for _, want := range []string{
		"item.id",
		"issue_field.id",
		"extra_fields[].issue_field_id",
		"field_type codes",
		"1 single-line text",
		"11 multi member",
		"builtin_fields",
	} {
		if !strings.Contains(description, want) {
			t.Errorf("description missing %q", want)
		}
	}
}
