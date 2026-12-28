package runner

import "encoding/json"

// Reads the pinned Runtime output-v2 envelope; it does not infer a Core class
// from diagnostic text, a process exit status or a missing result. Keep exact
// stdout bytes separately, including their final newline, after this check.
// The envelope names the Core version the stage's pack declares, exactly as an
// ordinary run holds it (evaluatorSpecMatches): pack is that pack's JSON, and
// an envelope that names another version, or a pack whose version Runner does
// not evaluate, is not an evaluation error.
func workflowEvaluationError(raw, pack []byte) bool {
	if len(raw) == 0 || len(raw) > maxOutput {
		return false
	}
	var declared struct {
		SpecVersion string `json:"specVersion"`
	}
	if json.Unmarshal(pack, &declared) != nil || !supportedEvaluatorSpec(declared.SpecVersion, nil) {
		return false
	}
	value, err := readInputJSONDepth(raw, 64)
	if err != nil {
		return false
	}
	object, ok := workflowObject(value, "outputVersion", "tool", "command", "status", "evaluationError", "diagnostics")
	if !ok || object["outputVersion"] != "2" || object["command"] != "experimental evaluate" || (object["status"] != "error" && object["status"] != "unsupported") {
		return false
	}
	tool, ok := workflowObject(object["tool"], "name", "version")
	if !ok {
		return false
	}
	if _, ok := tool["name"].(string); !ok {
		return false
	}
	if _, ok := tool["version"].(string); !ok {
		return false
	}
	failure, ok := workflowObject(object["evaluationError"], "class", "phase", "evaluatorSpecVersion")
	if !ok || failure["evaluatorSpecVersion"] != declared.SpecVersion {
		return false
	}
	switch failure["class"] {
	case "pack-not-conformant", "malformed-input", "unsupported-required-extension":
		if failure["phase"] != "preflight" {
			return false
		}
	case "resource-exhaustion":
		if failure["phase"] != "preflight" && failure["phase"] != "evaluation" {
			return false
		}
	default:
		return false
	}
	diagnostics, ok := object["diagnostics"].([]any)
	if !ok {
		return false
	}
	for _, value := range diagnostics {
		diagnostic, ok := workflowObject(value, "code", "codeStability", "layer", "severity", "instancePath", "message")
		if !ok {
			return false
		}
		for _, value := range diagnostic {
			if _, ok := value.(string); !ok {
				return false
			}
		}
	}
	return true
}
