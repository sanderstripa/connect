package core
import "strings"
func ParseImportLink(link string) (*NodeConfig,error) {
 return ParseEngineLink(strings.TrimSpace(link))
}
