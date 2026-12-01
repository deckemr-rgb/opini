package config

import "testing"

func TestLoadLLMDefaults(t *testing.T) {
	t.Setenv("OPINI_DATA", t.TempDir())
	t.Setenv("OPINI_DB_URL", "postgres://x@127.0.0.1:1/x")
	t.Setenv("OPINI_OLLAMA_URL", "")
	t.Setenv("OPINI_LLM_MODEL", "")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.OllamaURL != DefaultOllamaURL || c.LLMModel != DefaultLLMModel {
		t.Errorf("bawaan: url=%q model=%q", c.OllamaURL, c.LLMModel)
	}
	t.Setenv("OPINI_LLM_MODEL", "sealion-9b:q4_k_m")
	c, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.LLMModel != "sealion-9b:q4_k_m" {
		t.Errorf("OPINI_LLM_MODEL tidak dipakai: %q", c.LLMModel)
	}
}
