package promptrepo

import (
	"encoding/json"
	"reflect"
	"testing"
)

func conformanceRecipe() RecipeV1 {
	return RecipeV1{
		SchemaVersion: RecipeSchemaV1,
		ID:            "story",
		Steps: []RecipeStepV1{
			{ID: "render", Ref: "promptrepo://official/video/render@1.0.0?locale=en", Role: "main", Locale: "en", DependsOn: []string{"script"}, Bindings: map[string]InputBindingV1{"script": {Kind: "step_output", Ref: "script"}}},
			{ID: "script", Ref: "promptrepo://official/writing/script@1.0.0?locale=en", Role: "main", Locale: "en"},
		},
	}
}

func TestRecipeConformanceValidDAGAndProviderFree(t *testing.T) {
	request := RecipeConformanceRequest{Recipe: conformanceRecipe(), AvailableContractInputs: map[string][]InputDefinition{
		"render": {{Name: "script", Type: InputTypeString}},
	}}
	result := ValidateRecipeConformance(request)
	if !result.Conformant || result.ProviderCalls != 0 || !reflect.DeepEqual(result.Order, []string{"script", "render"}) {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.SchemaVersion != RecipeConformanceSchemaV1 {
		t.Fatalf("schema version = %q", result.SchemaVersion)
	}
}

func TestRecipeConformanceKeepsUnusedDependencyInClosure(t *testing.T) {
	recipe := conformanceRecipe()
	recipe.Steps[0].Bindings = nil
	result := ValidateRecipeConformance(RecipeConformanceRequest{Recipe: recipe})
	if !result.Conformant || !reflect.DeepEqual(result.Order, []string{"script", "render"}) {
		t.Fatalf("unused explicit dependency was not retained: %+v", result)
	}
}

func TestRecipeConformanceUnknownBinding(t *testing.T) {
	recipe := conformanceRecipe()
	recipe.Steps[0].Bindings = map[string]InputBindingV1{"missing": {Kind: "field", Ref: "missing"}}
	result := ValidateRecipeConformance(RecipeConformanceRequest{Recipe: recipe, AvailableContractInputs: map[string][]InputDefinition{
		"render": {{Name: "script", Type: InputTypeString}},
	}})
	if result.Conformant || !hasFinding(result, "BINDING_FIELD_UNKNOWN") {
		t.Fatalf("unknown binding accepted: %+v", result)
	}
}

func TestRecipeConformanceDuplicateAndInvalidRefs(t *testing.T) {
	recipe := conformanceRecipe()
	recipe.Steps[0].Ref = recipe.Steps[1].Ref
	recipe.Steps[1].Locale = "not a locale"
	recipe.Steps = append(recipe.Steps, RecipeStepV1{ID: "invalid", Ref: "not-a-ref", Locale: "not a locale"})
	result := ValidateRecipeConformance(RecipeConformanceRequest{Recipe: recipe})
	for _, code := range []string{"REF_INVALID", "LOCALE_INVALID"} {
		if !hasFinding(result, code) {
			t.Fatalf("missing %s in %+v", code, result.Findings)
		}
	}
	if hasFinding(result, "DUPLICATE_REF") {
		t.Fatal("repeated exact refs must remain compatible")
	}
}

func TestRecipeConformanceFindingsAreDeterministic(t *testing.T) {
	recipe := conformanceRecipe()
	recipe.Steps[0].Bindings = map[string]InputBindingV1{
		"zeta":  {Kind: "field", Ref: "zeta"},
		"alpha": {Kind: "field", Ref: "alpha"},
	}
	request := RecipeConformanceRequest{Recipe: recipe, AvailableContractInputs: map[string][]InputDefinition{"render": {{Name: "script", Type: InputTypeString}}}}
	left := ValidateRecipeConformance(request)
	right := ValidateRecipeConformance(request)
	if !reflect.DeepEqual(left.Findings, right.Findings) {
		t.Fatalf("findings are not deterministic: %#v %#v", left.Findings, right.Findings)
	}
}

func TestRecipeConformanceLegacyRecipeCompatibility(t *testing.T) {
	recipe := RecipeV1{SchemaVersion: RecipeSchemaV1, ID: "legacy", Steps: []RecipeStepV1{{ID: "main", Ref: "promptrepo://official/general/test@1.0.0"}}}
	if _, err := RecipeOrder(recipe); err != nil {
		t.Fatalf("legacy RecipeOrder changed: %v", err)
	}
	result := ValidateRecipeConformance(RecipeConformanceRequest{Recipe: recipe})
	if !result.Conformant {
		t.Fatalf("legacy recipe is not conformant: %+v", result)
	}
}

func TestDecodeRecipeConformanceRequestStrictAndProviderFree(t *testing.T) {
	body, err := json.Marshal(RecipeConformanceRequest{Recipe: conformanceRecipe()})
	if err != nil {
		t.Fatal(err)
	}
	request, err := DecodeRecipeConformanceRequest(body)
	if err != nil {
		t.Fatal(err)
	}
	result := RecipeConformance(request)
	if result.ProviderCalls != 0 {
		t.Fatalf("provider calls = %d", result.ProviderCalls)
	}
	if _, err := DecodeRecipeConformanceRequest([]byte(`{"recipe":{},"unknown":true}`)); err == nil {
		t.Fatal("unknown field accepted")
	}
}

func TestRecipeConformanceOutputAndAcceptanceWarnings(t *testing.T) {
	recipe := conformanceRecipe()
	recipe.Steps[0].Output = "accepted"
	result := ValidateRecipeConformance(RecipeConformanceRequest{Recipe: recipe, OutputChecks: true})
	if !hasFinding(result, "OUTPUT_PROJECTION_UNVERIFIED") || !hasFinding(result, "ACCEPTANCE_NAME_AMBIGUOUS") {
		t.Fatalf("missing additive warnings: %+v", result.Findings)
	}
	if result.Conformant == false {
		t.Fatalf("warnings must not invalidate result: %+v", result)
	}
}

func TestRecipeConformanceAcceptsQualifiedFieldRefsAndRejectsInvalidPresets(t *testing.T) {
	recipe := conformanceRecipe()
	recipe.Steps[0].Bindings = map[string]InputBindingV1{"script": {Kind: "field", Ref: "draft.topic"}}
	result := ValidateRecipeConformance(RecipeConformanceRequest{Recipe: recipe, AvailableContractInputs: map[string][]InputDefinition{
		"render": {{Name: "script", Type: InputTypeString}},
	}})
	if hasFinding(result, "BINDING_REF_INVALID") {
		t.Fatalf("qualified field ref rejected: %+v", result.Findings)
	}
	recipe.Presets = map[string]map[string]any{"bad name": {"": "value"}}
	result = ValidateRecipeConformance(RecipeConformanceRequest{Recipe: recipe})
	if !hasFinding(result, "PRESET_INVALID") || !hasFinding(result, "PRESET_FIELD_INVALID") || result.Conformant {
		t.Fatalf("invalid preset accepted: %+v", result)
	}
}

func TestRecipeConformanceRequiredInputWarningAndResolvedIdentity(t *testing.T) {
	recipe := conformanceRecipe()
	recipe.Steps[0].Locale = ""
	recipe.Steps[0].Role = ""
	recipe.Steps[0].Bindings = nil
	result := ValidateRecipeConformance(RecipeConformanceRequest{
		Recipe: recipe,
		ContractMetadata: map[string]RecipeContractMetadata{
			"render": {Ref: recipe.Steps[0].Ref, Locale: "en", Inputs: []InputDefinition{{Name: "script", Type: InputTypeString, Required: true}}},
		},
	})
	if hasFinding(result, "CONTRACT_LOCALE_MISMATCH") || hasFinding(result, "LOCALE_MISSING") {
		t.Fatalf("ref locale should satisfy omitted step locale: %+v", result.Findings)
	}
	if !hasFinding(result, "REQUIRED_INPUT_UNBOUND") || !hasFinding(result, "DEPENDENCY_ORDER_ONLY") {
		t.Fatalf("missing input or order-only warning: %+v", result.Findings)
	}
	recipe.Presets = map[string]map[string]any{"draft": {"render.script": "candidate"}}
	withPreset := ValidateRecipeConformance(RecipeConformanceRequest{Recipe: recipe, AvailableContractInputs: map[string][]InputDefinition{
		"render": {{Name: "script", Type: InputTypeString, Required: true}},
	}})
	if hasFinding(withPreset, "REQUIRED_INPUT_UNBOUND") {
		t.Fatalf("available preset ignored: %+v", withPreset.Findings)
	}
}

func hasFinding(result RecipeConformanceResult, code string) bool {
	for _, finding := range result.Findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}
