package core
import "testing"
func TestRemovedProtocolCannotImportOrStart(t *testing.T) {
    for _, link := range []string{"sudoku://test","https://example.com/subscription"} {
        if _, err := ParseImportLink(link); err == nil { t.Fatalf("accepted obsolete link %s",link) }
    }
    for _, proto := range []string{"sudoku",""} {
        if _, _, _, err := writeEngineRuntimeConfigs(&Store{runtimeDir:t.TempDir()}, &AppConfig{}, NodeConfig{Protocol:proto}); err==nil { t.Fatalf("accepted obsolete protocol %q",proto) }
    }
}
