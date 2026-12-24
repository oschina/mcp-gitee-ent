package issues

import (
	"fmt"

	"gitee.com/oschina/mcp-gitee-ent/utils"

	"github.com/mark3labs/mcp-go/mcp"
)

const extraFieldsDescription = "Custom field values for the issue. Each item is {issue_field_id, value}. " +
	"Call get_issue_type_custom_fields with the issue type ID first. Use the nested issue_field.id as issue_field_id; " +
	"do NOT use the outer data[].id (that is the type-binding reference id). " +
	"value is a string: field_type 1/2 text; 3 integer or 9 float as numeric string; 5/6/7/8 option ID(s) comma-separated; " +
	"10/11 member user ID(s) comma-separated; 4 date as yyyy-mm-dd. " +
	"For update, only listed fields are changed (partial update); an empty string removes that field from issue_extra and unlisted fields stay unchanged. " +
	"For create, empty values are ignored. " +
	"Read responses expose values as issue_extra entries keyed by issue_field (same value as the issue_field_id you sent) with a string value; list responses also include value_text labels and member_info for member fields."

func extraFieldsToolOption() mcp.ToolOption {
	return mcp.WithArray("extra_fields",
		mcp.Description(extraFieldsDescription),
		mcp.Items(map[string]any{
			"type": "object",
			"properties": map[string]any{
				"issue_field_id": map[string]any{
					"type":        "number",
					"description": "Custom field ID (issue_field.id from get_issue_type_custom_fields).",
				},
				"value": map[string]any{
					"type":        "string",
					"description": "Field value as a string. Option/member fields use comma-separated IDs; an empty string clears the field on update.",
				},
			},
			"required": []string{"issue_field_id", "value"},
		}),
	)
}

// normalizeExtraFields validates extra_fields and normalizes every value to a
// string plus a positive integer issue_field_id, matching the backend payload
// shape {issue_field_id, value}.
func normalizeExtraFields(arguments map[string]any) error {
	raw, present := arguments["extra_fields"]
	if !present {
		return nil
	}
	if raw == nil {
		delete(arguments, "extra_fields")
		return nil
	}
	items := make([]map[string]any, 0)
	switch typed := raw.(type) {
	case []any:
		for index, item := range typed {
			object, ok := item.(map[string]any)
			if !ok {
				return fmt.Errorf("extra_fields[%d] must be an object with issue_field_id and value", index)
			}
			items = append(items, object)
		}
	case []map[string]any:
		items = append(items, typed...)
	case map[string]any:
		// Accept a single object for convenience; the documented form is an array.
		items = append(items, typed)
	default:
		return fmt.Errorf("extra_fields must be an array of {issue_field_id, value} objects")
	}
	normalized := make([]map[string]any, 0, len(items))
	seen := map[int]bool{}
	for index, item := range items {
		rawFieldID, ok := item["issue_field_id"]
		if !ok || rawFieldID == nil {
			return fmt.Errorf("extra_fields[%d].issue_field_id is required", index)
		}
		fieldID, err := utils.SafelyConvertToInt(rawFieldID)
		if err != nil || fieldID <= 0 {
			return fmt.Errorf("extra_fields[%d].issue_field_id must be a positive integer", index)
		}
		if seen[fieldID] {
			return fmt.Errorf("extra_fields contains duplicate issue_field_id %d", fieldID)
		}
		seen[fieldID] = true
		rawValue, hasValue := item["value"]
		if !hasValue {
			return fmt.Errorf("extra_fields[%d].value is required (use an empty string to clear on update)", index)
		}
		value := ""
		if rawValue != nil {
			converted, convertErr := utils.SafelyConvertToString(rawValue)
			if convertErr != nil {
				return fmt.Errorf("extra_fields[%d].value must be a string or number", index)
			}
			value = converted
		}
		normalized = append(normalized, map[string]any{
			"issue_field_id": fieldID,
			"value":          value,
		})
	}
	arguments["extra_fields"] = normalized
	return nil
}
