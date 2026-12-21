package recorder

import (
	"github.com/HIMMIREDA/llmgw/internal/usage"
)

type Recorder interface {
	Record(event usage.Event) bool
}
