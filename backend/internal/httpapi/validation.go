package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"screenshot-to-code/backend/internal/generation"
	"slices"
	"strings"
	"unicode/utf8"
)

type fieldError struct {
	Type     string `json:"type"`
	Location []any  `json:"loc"`
	Message  string `json:"msg"`
	Input    any    `json:"input"`
}

func validationErrors(w http.ResponseWriter, problems []fieldError) {
	JSON(w, 422, map[string]any{"detail": problems})
}
func missingField(key string, input any) fieldError {
	return fieldError{"missing", []any{"body", key}, "Field required", input}
}

func jsonErrorLocation(body []byte, syntax *json.SyntaxError) (int, string) {
	offset := int(syntax.Offset) - 1
	message := syntax.Error()
	const property = "Expecting property name enclosed in double quotes"
	switch message {
	case "invalid character '}' looking for beginning of object key string":
		message = property
	case "unexpected end of JSON input":
		offset = len(body)
		// At EOF encoding/json drops the scanner's expectation. An invalid
		// byte at that same position makes it report the pending token.
		var raw json.RawMessage
		err := json.Unmarshal(append(body, 0), &raw)
		switch strings.TrimPrefix(err.Error(), `invalid character '\x00' `) {
		case "looking for beginning of value":
			message = "Expecting value"
		case "looking for beginning of object key string":
			message = property
		case "after object key":
			message = "Expecting ':' delimiter"
		case "after array element", "after object key:value pair":
			message = "Expecting ',' delimiter"
		}
	}
	return utf8.RuneCount(body[:offset]), message
}

func objectBody(w http.ResponseWriter, r *http.Request) (map[string]json.RawMessage, bool) {
	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		Detail(w, 400, "There was an error parsing the body")
		return nil, false
	}
	if ct := r.Header.Get("Content-Type"); len(rawBody) > 0 && ct != "" {
		mediaType, _, _ := strings.Cut(ct, ";")
		subtype, application := strings.CutPrefix(strings.ToLower(strings.TrimSpace(mediaType)), "application/")
		if !application || strings.Contains(subtype, "/") || (subtype != "json" && !strings.HasSuffix(subtype, "+json")) {
			validationErrors(w, []fieldError{{"model_attributes_type", []any{"body"}, "Input should be a valid dictionary or object to extract fields from", string(rawBody)}})
			return nil, false
		}
	}
	b := bytes.TrimSpace(rawBody)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		validationErrors(w, []fieldError{{"missing", []any{"body"}, "Field required", nil}})
		return nil, false
	}
	var input map[string]json.RawMessage
	if err := json.Unmarshal(rawBody, &input); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			position, message := jsonErrorLocation(rawBody, syntax)
			detail := map[string]any{
				"type": "json_invalid", "loc": []any{"body", position}, "msg": "JSON decode error",
				"input": map[string]any{}, "ctx": map[string]string{"error": message},
			}
			JSON(w, 422, map[string]any{"detail": []any{detail}})
		} else {
			validationErrors(w, []fieldError{{"model_attributes_type", []any{"body"}, "Input should be a valid dictionary or object to extract fields from", json.RawMessage(b)}})
		}
		return nil, false
	}
	return input, true
}

// readBody accepts the string, boolean and string-list fields used by the eval APIs.
// Field errors are returned in declaration order, matching the client contract.
func readBody(w http.ResponseWriter, r *http.Request, dst any, required ...string) bool {
	input, ok := objectBody(w, r)
	if !ok {
		return false
	}
	var problems []any
	row := reflect.ValueOf(dst).Elem()
	for i := 0; i < row.NumField(); i++ {
		value := row.Field(i)
		name := row.Type().Field(i).Tag.Get("json")
		raw, present := input[name]
		mandatory := slices.Contains(required, name)
		if !present {
			if mandatory {
				problems = append(problems, missingField(name, input))
			}
			continue
		}
		location := []any{"body", name}
		nullable := name == "name" || name == "set_name"
		if string(raw) == "null" && nullable {
			continue
		}
		switch value.Kind() {
		case reflect.Bool:
			if string(raw) == "null" {
				problems = append(problems, fieldError{"bool_type", location, "Input should be a valid boolean", raw})
				continue
			}
			var flag bool
			if !parseBoolean(raw, &flag) {
				problems = append(problems, fieldError{"bool_parsing", location, "Input should be a valid boolean, unable to interpret input", raw})
			} else {
				value.SetBool(flag)
			}
		case reflect.String:
			var s string
			if name == "stack" {
				if json.Unmarshal(raw, &s) != nil || !slices.Contains(generation.Stacks, s) {
					options := make([]string, len(generation.Stacks))
					for n, v := range generation.Stacks {
						options[n] = "'" + v + "'"
					}
					expected := strings.Join(options[:len(options)-1], ", ") + " or " + options[len(options)-1]
					problems = append(problems, map[string]any{"type": "literal_error", "loc": location, "msg": "Input should be " + expected, "input": raw, "ctx": map[string]string{"expected": expected}})
					continue
				}
			} else if string(raw) == "null" || json.Unmarshal(raw, &s) != nil {
				problems = append(problems, fieldError{"string_type", location, "Input should be a valid string", raw})
				continue
			}
			value.SetString(s)
		case reflect.Slice:
			var list []json.RawMessage
			if json.Unmarshal(raw, &list) != nil || list == nil {
				problems = append(problems, fieldError{"list_type", location, "Input should be a valid list", raw})
				continue
			}
			result := make([]string, len(list))
			for n, b := range list {
				if string(b) == "null" || json.Unmarshal(b, &result[n]) != nil {
					problems = append(problems, fieldError{"string_type", []any{"body", name, n}, "Input should be a valid string", b})
				}
			}
			value.Set(reflect.ValueOf(result))
		}
	}
	if len(problems) > 0 {
		JSON(w, 422, map[string]any{"detail": problems})
		return false
	}
	return true
}
func parseBoolean(raw json.RawMessage, out *bool) bool {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		text = string(raw)
	}
	switch strings.ToLower(text) {
	case "1", "true", "yes", "y", "on", "t":
		*out = true
		return true
	case "0", "false", "no", "n", "off", "f":
		*out = false
		return true
	}
	return false
}
