package api

import (
	"encoding/json"
	"errors"
	"strings"
)

type Content struct {
	Text  string
	Parts []ContentPart
}

func (c *Content) UnmarshalJSON(b []byte) error {
	isText := b[0] == '"'
	if !isText && b[0] != '[' && string(b) != "null" {
		return errors.New("content: must be a string, an array of parts, or null")
	}
	var err error
	if isText {
		err = json.Unmarshal(b, &c.Text)
	} else {
		err = json.Unmarshal(b, &c.Parts)
	}

	if err != nil {
		return err
	}
	return nil
}

func (c Content) MarshalJSON() ([]byte, error) {
	if c.Parts != nil {
		return json.Marshal(c.Parts)
	}
	if c.Text != "" {
		return json.Marshal(c.Text)
	}

	return []byte("null"), nil
}

func (c Content) String() string {
	if c.Parts != nil {
		var text strings.Builder
		for _, part := range c.Parts {
			if part.Type == ContentPartText {
				text.WriteString(part.Text)
				text.WriteString("\n")
			}
		}
		return text.String()
	}
	return c.Text
}

type ContentPartType string

const (
	ContentPartText     ContentPartType = "text"
	ContentPartImageURL ContentPartType = "image_url"
)
