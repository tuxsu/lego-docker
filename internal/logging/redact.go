package logging

import (
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/tuxsu/lego-docker/internal/config"
)

const redacted = "[REDACTED]"

var sensitiveKey = regexp.MustCompile(`(?i)(password|passwd|secret|token|authorization|private.?key|api.?key|credential|(^|[._-])(eab|kid|hmac)([._-]|$))`)
var privatePatterns = streamPatterns(nil)
var urlCredentials = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^\s/@]+(?::[^\s/@]*)?@`)
var urlQuery = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://[^\s?]+)\?[^\s]*`)
var assignments = regexp.MustCompile(`(?i)((?:password|passwd|secret|token|authorization|api[_-]?key|credential)\s*[:=]\s*)[^\s,;]+`)
var bearer = regexp.MustCompile(`(?i)\bBearer\s+[^\s,;]+`)

type redactor struct {
	values   []string
	patterns *prefixNode
}

func newRedactor(secrets []string) *redactor {
	values := append([]string(nil), secrets...)
	// Lego's first-use JSON logs escape quotes and path separators before redaction.
	for _, secret := range secrets {
		encoded, _ := json.Marshal(secret)
		escaped := string(encoded[1 : len(encoded)-1])
		if escaped != secret {
			values = append(values, escaped)
		}
	}
	sort.Slice(values, func(first, second int) bool { return len(values[first]) > len(values[second]) })
	return &redactor{values: values, patterns: streamPatterns(values)}
}

func (redactor *redactor) text(value string) string {
	if strings.Contains(value, pemBegin) {
		filter := streamRedactor{root: privatePatterns}
		var output strings.Builder
		emit := func(character byte) { _ = output.WriteByte(character) }
		for index := range len(value) {
			filter.write(value[index], emit)
		}
		filter.close(emit)
		value = output.String()
	}
	for _, secret := range redactor.values {
		if secret != "" {
			value = strings.ReplaceAll(value, secret, redacted)
		}
	}
	value = urlCredentials.ReplaceAllString(value, "${1}"+redacted+"@")
	value = urlQuery.ReplaceAllString(value, "${1}?"+redacted)
	value = assignments.ReplaceAllString(value, "${1}"+redacted)
	return bearer.ReplaceAllString(value, "Bearer "+redacted)
}

func (redactor *redactor) value(value any) any {
	switch typed := value.(type) {
	case string:
		return redactor.text(typed)
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, entry := range typed {
			safeKey := redactor.text(key)
			if sensitiveKey.MatchString(key) || strings.EqualFold(key, "key") {
				result[safeKey] = redacted
			} else {
				result[safeKey] = redactor.value(entry)
			}
		}
		return result
	case []any:
		result := make([]any, len(typed))
		for index, entry := range typed {
			result[index] = redactor.value(entry)
		}
		return result
	case nil, bool, float32, float64, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, uintptr, json.Number:
		return typed
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			return redacted
		}
		var decoded any
		decoder := json.NewDecoder(strings.NewReader(string(encoded)))
		decoder.UseNumber()
		if err := decoder.Decode(&decoded); err != nil {
			return redacted
		}
		return redactor.value(decoded)
	}
}

type redactingCore struct {
	core     zapcore.Core
	redactor *redactor
	options  config.Logging
	fields   []zapcore.Field
	internal zapcore.WriteSyncer
}

func (core *redactingCore) Enabled(level zapcore.Level) bool {
	return core.core.Enabled(level)
}

func (core *redactingCore) With(fields []zapcore.Field) zapcore.Core {
	all := append([]zapcore.Field(nil), core.fields...)
	for _, field := range fields {
		if field.Type == zapcore.NamespaceType {
			all = append(all, field)
		} else {
			all = append(all, core.cleanFields([]zapcore.Field{field})...)
		}
	}
	return &redactingCore{core: core.core, redactor: core.redactor, options: core.options, fields: all, internal: core.internal}
}

func (core *redactingCore) Check(entry zapcore.Entry, checked *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	if core.Enabled(entry.Level) {
		return checked.AddCore(entry, core)
	}
	return checked
}

func (core *redactingCore) Write(entry zapcore.Entry, fields []zapcore.Field) error {
	entry.Message = core.redactor.text(entry.Message)
	entry.LoggerName = core.redactor.text(entry.LoggerName)
	entry.Stack = core.redactor.text(entry.Stack)
	entry.Caller.File = core.redactor.text(entry.Caller.File)
	all := append([]zapcore.Field(nil), core.fields...)
	all = core.cleanFields(append(all, fields...))
	if err := core.core.Write(entry, all); err != nil {
		return &redactedError{cause: err, message: core.redactor.text(err.Error())}
	}
	return nil
}

func (core *redactingCore) Sync() error {
	if err := errors.Join(core.core.Sync(), core.internal.Sync()); err != nil {
		return &redactedError{cause: err, message: core.redactor.text(err.Error())}
	}
	return nil
}

type redactedError struct {
	cause   error
	message string
}

func (err *redactedError) Error() string { return err.message }
func (err *redactedError) Unwrap() error { return err.cause }

func (core *redactingCore) cleanFields(fields []zapcore.Field) []zapcore.Field {
	encoder := zapcore.NewMapObjectEncoder()
	for _, field := range fields {
		field.AddTo(encoder)
	}
	safe := core.redactor.value(encoder.Fields).(map[string]any)
	result := make([]zapcore.Field, 0, len(safe))
	for key, value := range safe {
		result = append(result, zap.Any(key, value))
	}
	sort.Slice(result, func(first, second int) bool { return result[first].Key < result[second].Key })
	return result
}

func (core *redactingCore) lineOptions() (bool, int) {
	return core.options.CommandOutput, core.options.MaxLineBytes
}

func (core *redactingCore) streamPatterns() *prefixNode { return core.redactor.patterns }
