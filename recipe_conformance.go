package promptrepo

import (
	"sort"
	"strings"
)

// RecipeConformanceSchemaV1 is the provider-free recipe conformance result
// schema. Conformance only inspects the recipe and optional contract metadata;
// it never renders templates or calls a provider.
const RecipeConformanceSchemaV1 = "promptrepo.recipe-conformance.v1"

type RecipeConformanceRequest struct {
	Recipe RecipeV1 `json:"recipe"`

	// Contracts and AvailableContracts are keyed by step id or exact recipe ref.
	// AvailableContracts is the preferred name; Contracts is retained as an
	// additive convenience for callers that already use that terminology.
	Contracts          map[string]TemplateContract `json:"contracts,omitempty"`
	AvailableContracts map[string]TemplateContract `json:"available_contracts,omitempty"`

	// AvailableContractInputs is a small metadata-only alternative to supplying
	// a complete TemplateContract. A present, empty slice means the contract has
	// no inputs and therefore makes every recipe binding field unknown.
	AvailableContractInputs map[string][]InputDefinition      `json:"available_contract_inputs,omitempty"`
	ContractMetadata        map[string]RecipeContractMetadata `json:"contract_metadata,omitempty"`

	// OutputChecks is deliberately opt-in. Current template contracts do not
	// describe output schemas, so conformance reports an explicit warning rather
	// than guessing semantic output compatibility.
	OutputChecks bool `json:"output_checks,omitempty"`

	// AcceptanceNames are exploratory names supplied by a caller. They are not
	// an execution or approval signal; ambiguous matches produce warnings.
	AcceptanceNames []string `json:"acceptance_names,omitempty"`
}

// RecipeContractMetadata binds optional identity and input metadata to a step
// or exact ref. It is intentionally additive to TemplateContract, whose public
// shape does not carry ref/role/locale identity.
type RecipeContractMetadata struct {
	Ref      string            `json:"ref,omitempty"`
	Role     string            `json:"role,omitempty"`
	Locale   string            `json:"locale,omitempty"`
	Inputs   []InputDefinition `json:"inputs,omitempty"`
	Contract *TemplateContract `json:"contract,omitempty"`
}

type RecipeConformanceFinding struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Step     string `json:"step,omitempty"`
	Field    string `json:"field,omitempty"`
	Ref      string `json:"ref,omitempty"`
	Message  string `json:"message"`
}

type RecipeConformanceResult struct {
	SchemaVersion string                     `json:"schema_version"`
	Conformant    bool                       `json:"conformant"`
	Valid         bool                       `json:"valid"`
	Order         []string                   `json:"order,omitempty"`
	Findings      []RecipeConformanceFinding `json:"findings,omitempty"`
	ProviderCalls int                        `json:"provider_calls"`
}

// DecodeRecipeConformanceRequest decodes the strict JSON request envelope.
// DecodePromptJSON also rejects duplicate keys, unknown fields, excessive
// nesting, trailing data, and oversized input.
func DecodeRecipeConformanceRequest(body []byte) (RecipeConformanceRequest, error) {
	var request RecipeConformanceRequest
	if err := DecodePromptJSON(body, &request); err != nil {
		return RecipeConformanceRequest{}, err
	}
	return request, nil
}

// ValidateRecipeConformance performs deterministic, provider-free recipe
// validation. It returns findings instead of an error so callers can display a
// complete conformance report in one pass.
func ValidateRecipeConformance(request RecipeConformanceRequest) RecipeConformanceResult {
	result := RecipeConformanceResult{SchemaVersion: RecipeConformanceSchemaV1, ProviderCalls: 0}
	add := func(code, severity, step, field, ref, message string) {
		result.Findings = append(result.Findings, RecipeConformanceFinding{Code: code, Severity: severity, Step: step, Field: field, Ref: ref, Message: message})
	}
	recipe := request.Recipe
	if recipe.SchemaVersion != RecipeSchemaV1 {
		add("SCHEMA_UNSUPPORTED", "error", "", "", "", "recipe schema is unsupported")
	}
	if !packageID.MatchString(recipe.ID) {
		add("RECIPE_ID_INVALID", "error", "", "", "", "recipe id is invalid")
	}
	if len(recipe.Steps) == 0 || len(recipe.Steps) > 128 {
		add("STEP_COUNT_INVALID", "error", "", "", "", "recipe step count is outside the supported range")
	}
	for name, values := range recipe.Presets {
		if !packageID.MatchString(name) {
			add("PRESET_INVALID", "error", "", "", name, "preset name is invalid")
		}
		for field := range values {
			if field == "" || len(field) > 160 {
				add("PRESET_FIELD_INVALID", "error", "", field, name, "preset field is empty or too long")
			}
		}
	}

	steps := make(map[string]RecipeStepV1, len(recipe.Steps))
	for _, step := range recipe.Steps {
		if !packageID.MatchString(step.ID) {
			add("STEP_ID_INVALID", "error", step.ID, "", step.Ref, "step id is invalid")
		} else if _, exists := steps[step.ID]; exists {
			add("DUPLICATE_STEP", "error", step.ID, "", step.Ref, "step id is duplicated")
		} else {
			steps[step.ID] = step
		}
		parsed, err := ParseRef(step.Ref)
		if err != nil {
			add("REF_INVALID", "error", step.ID, "", step.Ref, "step ref must be an exact prompt repository ref")
		} else {
			if step.Locale != "" && !validLocale(step.Locale) {
				add("LOCALE_INVALID", "error", step.ID, "", step.Ref, "step locale is invalid")
			}
			if parsed.Locale != "" && step.Locale != "" && parsed.Locale != step.Locale {
				add("LOCALE_MISMATCH", "error", step.ID, "", step.Ref, "step locale does not match the ref locale")
			}
		}
		if step.Role != "" && !companionIdentifierPattern.MatchString(step.Role) {
			add("ROLE_INVALID", "error", step.ID, "", step.Ref, "step role is invalid")
		}
		for field, binding := range step.Bindings {
			if !inputNamePattern.MatchString(field) {
				add("BINDING_FIELD_INVALID", "error", step.ID, field, binding.Ref, "binding field is invalid")
			}
			if binding.Ref == "" || len(binding.Ref) > 160 {
				add("BINDING_REF_INVALID", "error", step.ID, field, binding.Ref, "binding ref is empty or too long")
			}
			switch binding.Kind {
			case "field", "source", "step_output":
			default:
				add("BINDING_KIND_INVALID", "error", step.ID, field, binding.Ref, "binding kind is unsupported")
			}
			if binding.Kind == "field" && (strings.TrimSpace(binding.Ref) == "" || len(binding.Ref) > 160) {
				add("BINDING_REF_INVALID", "error", step.ID, field, binding.Ref, "field binding ref is empty or too long")
			}
			if binding.Kind == "step_output" && binding.Ref == step.ID {
				add("RECIPE_CYCLE", "error", step.ID, field, binding.Ref, "step output binding cannot reference its own step")
			}
		}
		if step.Output != "" {
			severity := "warning"
			message := "output projection cannot be semantically verified because contracts do not expose output metadata"
			if request.OutputChecks {
				message = "output projection checks were requested, but contracts do not expose output metadata"
			}
			add("OUTPUT_PROJECTION_UNVERIFIED", severity, step.ID, "output_requirement", step.Output, message)
		}
	}

	// Compare optional contract metadata against the exact recipe identity.
	for _, step := range recipe.Steps {
		metadata, ok := request.ContractMetadata[step.ID]
		if !ok {
			metadata, ok = request.ContractMetadata[step.Ref]
		}
		if !ok {
			continue
		}
		if metadata.Ref != "" && metadata.Ref != step.Ref {
			add("CONTRACT_REF_MISMATCH", "error", step.ID, "", step.Ref, "available contract ref does not exactly match the recipe ref")
		}
		if metadata.Role != "" && step.Role != "" && metadata.Role != step.Role {
			add("CONTRACT_ROLE_MISMATCH", "error", step.ID, "role", step.Ref, "available contract role does not exactly match the recipe role")
		}
		effectiveLocale := step.Locale
		if effectiveLocale == "" {
			if parsed, parseErr := ParseRef(step.Ref); parseErr == nil {
				effectiveLocale = parsed.Locale
			}
		}
		if metadata.Locale != "" && effectiveLocale != "" && metadata.Locale != effectiveLocale {
			add("CONTRACT_LOCALE_MISMATCH", "error", step.ID, "locale", step.Ref, "available contract locale does not exactly match the recipe locale")
		}
	}

	// Build the complete dependency closure. Explicit dependencies are retained
	// even when they are not used by a binding: they are valid ordering edges.
	graph := make(map[string][]string, len(steps))
	for _, step := range recipe.Steps {
		seenDeps := map[string]bool{}
		for _, dependency := range step.DependsOn {
			if seenDeps[dependency] {
				add("DUPLICATE_DEPENDENCY", "error", step.ID, "", dependency, "dependency is duplicated")
				continue
			}
			seenDeps[dependency] = true
			if _, exists := steps[dependency]; !exists {
				add("DEPENDENCY_UNKNOWN", "error", step.ID, "", dependency, "dependency step does not exist")
				continue
			}
			graph[step.ID] = append(graph[step.ID], dependency)
			used := false
			for _, binding := range step.Bindings {
				if binding.Kind == "step_output" && binding.Ref == dependency {
					used = true
					break
				}
			}
			if !used {
				add("DEPENDENCY_ORDER_ONLY", "warning", step.ID, "", dependency, "explicit dependency orders steps but does not bind an output")
			}
		}
		for field, binding := range step.Bindings {
			if binding.Kind != "step_output" {
				continue
			}
			if _, exists := steps[binding.Ref]; !exists {
				add("STEP_OUTPUT_UNKNOWN", "error", step.ID, field, binding.Ref, "step output binding references an unknown step")
				continue
			}
			if !seenDeps[binding.Ref] {
				graph[step.ID] = append(graph[step.ID], binding.Ref)
			}
		}
		sort.Strings(graph[step.ID])
	}

	visited, active := map[string]bool{}, map[string]bool{}
	var order []string
	var visit func(string)
	visit = func(id string) {
		if active[id] {
			add("RECIPE_CYCLE", "error", id, "", id, "recipe dependency graph contains a cycle")
			return
		}
		if visited[id] {
			return
		}
		active[id] = true
		for _, dependency := range graph[id] {
			visit(dependency)
		}
		active[id] = false
		visited[id] = true
		order = append(order, id)
	}
	ids := make([]string, 0, len(steps))
	for id := range steps {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		visit(id)
	}
	result.Order = order

	// Contract metadata is checked only when supplied. This keeps the core
	// useful with legacy recipes while making known contracts fail closed.
	for _, step := range recipe.Steps {
		inputs, supplied := conformanceInputs(request, step)
		if !supplied {
			continue
		}
		known := make(map[string]struct{}, len(inputs))
		for _, input := range inputs {
			known[input.Name] = struct{}{}
		}
		bound := make(map[string]bool, len(step.Bindings))
		for field, binding := range step.Bindings {
			if _, exists := known[field]; !exists {
				add("BINDING_FIELD_UNKNOWN", "error", step.ID, field, binding.Ref, "binding field is not declared by the available contract")
				continue
			}
			bound[field] = true
		}
		for _, input := range inputs {
			presetAvailable := false
			for _, values := range recipe.Presets {
				if value, exists := values[step.ID+"."+input.Name]; exists && value != nil {
					presetAvailable = true
					break
				}
			}
			if input.Required && input.Default == nil && !bound[input.Name] && !presetAvailable {
				add("REQUIRED_INPUT_UNBOUND", "warning", step.ID, input.Name, step.Ref, "required contract input needs runtime input; no binding, default, or preset is available")
			}
		}
	}

	// Acceptance names are intentionally exploratory. Names that look like an
	// approval or production gate are ambiguous even when used only once.
	acceptance := append([]string(nil), request.AcceptanceNames...)
	for _, step := range recipe.Steps {
		if step.Output != "" {
			acceptance = append(acceptance, step.Output)
		}
		if request.OutputChecks {
			for field, binding := range step.Bindings {
				if binding.Kind == "step_output" {
					add("OUTPUT_PROJECTION_UNVERIFIED", "warning", step.ID, field, binding.Ref, "step output compatibility cannot be semantically verified because contracts do not expose output metadata")
				}
			}
		}
	}
	counts := map[string]int{}
	for _, name := range acceptance {
		name = strings.TrimSpace(name)
		if name != "" {
			counts[name]++
		}
	}
	for name, count := range counts {
		lower := strings.ToLower(name)
		if count > 1 || lower == "accepted" || lower == "approved" || lower == "final" || lower == "production" || lower == "published" {
			add("ACCEPTANCE_NAME_AMBIGUOUS", "warning", "", "", name, "acceptance-like name is ambiguous and is not an approval or production signal")
		}
	}

	sort.SliceStable(result.Findings, func(i, j int) bool {
		left, right := result.Findings[i], result.Findings[j]
		if severityRank(left.Severity) != severityRank(right.Severity) {
			return severityRank(left.Severity) < severityRank(right.Severity)
		}
		if left.Step != right.Step {
			return left.Step < right.Step
		}
		if left.Field != right.Field {
			return left.Field < right.Field
		}
		if left.Ref != right.Ref {
			return left.Ref < right.Ref
		}
		if left.Code != right.Code {
			return left.Code < right.Code
		}
		return left.Message < right.Message
	})
	result.Conformant = true
	for _, finding := range result.Findings {
		if finding.Severity == "error" {
			result.Conformant = false
			break
		}
	}
	result.Valid = result.Conformant
	return result
}

// RecipeConformance is a short alias for callers that use noun-based APIs.
func RecipeConformance(request RecipeConformanceRequest) RecipeConformanceResult {
	return ValidateRecipeConformance(request)
}

func conformanceInputs(request RecipeConformanceRequest, step RecipeStepV1) ([]InputDefinition, bool) {
	if metadata, ok := request.ContractMetadata[step.ID]; ok {
		if metadata.Contract != nil {
			return metadata.Contract.Inputs, true
		}
		return metadata.Inputs, true
	}
	if metadata, ok := request.ContractMetadata[step.Ref]; ok {
		if metadata.Contract != nil {
			return metadata.Contract.Inputs, true
		}
		return metadata.Inputs, true
	}
	for _, contracts := range []map[string]TemplateContract{request.AvailableContracts, request.Contracts} {
		if contract, ok := contracts[step.ID]; ok {
			return contract.Inputs, true
		}
		if contract, ok := contracts[step.Ref]; ok {
			return contract.Inputs, true
		}
	}
	for _, inputs := range []map[string][]InputDefinition{request.AvailableContractInputs} {
		if value, ok := inputs[step.ID]; ok {
			return value, true
		}
		if value, ok := inputs[step.Ref]; ok {
			return value, true
		}
	}
	return nil, false
}

func severityRank(severity string) int {
	if severity == "error" {
		return 0
	}
	return 1
}
