package agent

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/what1f/kitter/internal/domain"
)

func parseSkills(raw json.RawMessage) (*SkillsSpec, error) {
	var rs rawSkills
	if err := decodeStrict(raw, &rs); err != nil {
		return nil, fmt.Errorf("invalid skills: %w", err)
	}
	if !isPresent(rs.Roots) {
		return nil, errors.New("skills.roots is required")
	}

	out := &SkillsSpec{
		Scan:       DefaultScanOptions(),
		Metadata:   MetadataStrict,
		Validate:   ValidationAgentSkills,
		ID:         SkillIDName,
		Visibility: VisibilityRuleFrontmatter,
		PromptPath: PromptPathNone,
		Collision:  CollisionFirstWins,
		Catalog:    CatalogSpec{Format: "xml"},
	}

	var err error
	if out.Roots, err = parseRoots(rs.Roots); err != nil {
		return nil, fmt.Errorf("invalid skills.roots: %w", err)
	}
	if isPresent(rs.Scan) {
		if out.Scan, err = parseScanOptions(rs.Scan); err != nil {
			return nil, fmt.Errorf("invalid skills.scan: %w", err)
		}
	}
	if err := parseSkillEnums(&rs, out); err != nil {
		return nil, err
	}
	if isPresent(rs.Builtins) {
		if out.Builtins, err = parseHookMarker(rs.Builtins); err != nil {
			return nil, fmt.Errorf("invalid skills.builtins: %w", err)
		}
	}
	if isPresent(rs.Filter) {
		if out.Filter, err = parseHookMarker(rs.Filter); err != nil {
			return nil, fmt.Errorf("invalid skills.filter: %w", err)
		}
	}
	if isPresent(rs.Resolve) {
		if out.Resolve, err = parseHookMarker(rs.Resolve); err != nil {
			return nil, fmt.Errorf("invalid skills.resolve: %w", err)
		}
	}
	if isPresent(rs.Catalog) {
		if out.Catalog, err = parseCatalog(rs.Catalog); err != nil {
			return nil, fmt.Errorf("invalid skills.catalog: %w", err)
		}
	}
	return out, nil
}

func parseSkillEnums(rs *rawSkills, out *SkillsSpec) error {
	if rs.Metadata != nil {
		switch MetadataMode(*rs.Metadata) {
		case MetadataStrict, MetadataBodyFallback, MetadataProvider:
			out.Metadata = MetadataMode(*rs.Metadata)
		default:
			return fmt.Errorf("unknown skills.metadata %q", *rs.Metadata)
		}
	}
	if rs.Validate != nil {
		switch ValidationMode(*rs.Validate) {
		case ValidationAgentSkills, ValidationNone:
			out.Validate = ValidationMode(*rs.Validate)
		default:
			return fmt.Errorf("unknown skills.validate %q", *rs.Validate)
		}
	}
	if rs.ID != nil {
		switch SkillIDMode(*rs.ID) {
		case SkillIDName, SkillIDPath:
			out.ID = SkillIDMode(*rs.ID)
		default:
			return fmt.Errorf("unknown skills.id %q", *rs.ID)
		}
	}
	if rs.Visibility != nil {
		switch VisibilityRule(*rs.Visibility) {
		case VisibilityRuleFrontmatter, VisibilityRuleAutomatic:
			out.Visibility = VisibilityRule(*rs.Visibility)
		default:
			return fmt.Errorf("unknown skills.visibility %q", *rs.Visibility)
		}
	}
	if rs.PromptPath != nil {
		switch PromptPathMode(*rs.PromptPath) {
		case PromptPathNone, PromptPathFile:
			out.PromptPath = PromptPathMode(*rs.PromptPath)
		default:
			return fmt.Errorf("unknown skills.promptPath %q", *rs.PromptPath)
		}
	}
	if rs.Collision != nil {
		switch CollisionMode(*rs.Collision) {
		case CollisionFirstWins, CollisionLastWins, CollisionKeepAll:
			out.Collision = CollisionMode(*rs.Collision)
		default:
			return fmt.Errorf("unknown skills.collision %q", *rs.Collision)
		}
	}
	return nil
}

func parseRoots(raw json.RawMessage) (RootsSpec, error) {
	if h, err := parseHookMarker(raw); err == nil {
		return RootsSpec{Hook: h}, nil
	}
	var decl RootsDecl
	if err := decodeStrict(raw, &decl); err != nil {
		return RootsSpec{}, err
	}
	return RootsSpec{Decl: &decl}, nil
}

func parseScanOptions(raw json.RawMessage) (domain.ScanOptions, error) {
	var rs rawScanOptions
	if err := decodeStrict(raw, &rs); err != nil {
		return domain.ScanOptions{}, err
	}
	mode := domain.ScanMode(rs.Mode)
	if mode != domain.ScanModeRecursive && mode != domain.ScanModeDirectChildren {
		return domain.ScanOptions{}, fmt.Errorf("unknown scan mode %q", rs.Mode)
	}
	opts := domain.ScanOptions{
		Mode:                mode,
		IncludeHidden:       rs.IncludeHidden,
		SkipNodeModules:     rs.SkipNodeModules,
		RespectIgnoreFiles:  rs.RespectIgnoreFiles,
		IncludeRootManifest: rs.IncludeRootManifest,
	}
	if rs.MaxDepth != nil {
		if *rs.MaxDepth < 0 {
			return domain.ScanOptions{}, errors.New("scan.maxDepth must be >= 0")
		}
		opts.MaxDepth = *rs.MaxDepth
	}
	if rs.MaxDirectories != nil {
		if *rs.MaxDirectories < 0 {
			return domain.ScanOptions{}, errors.New("scan.maxDirectories must be >= 0")
		}
		opts.MaxDirectories = *rs.MaxDirectories
	}
	if rs.MaxEntries != nil {
		if *rs.MaxEntries < 0 {
			return domain.ScanOptions{}, errors.New("scan.maxEntries must be >= 0")
		}
		opts.MaxEntries = *rs.MaxEntries
	}
	return opts, nil
}

func parseCatalog(raw json.RawMessage) (CatalogSpec, error) {
	var xmlSpec struct {
		Format string `json:"format"`
	}
	if err := decodeStrict(raw, &xmlSpec); err == nil && xmlSpec.Format != "" {
		if xmlSpec.Format != "xml" {
			return CatalogSpec{}, fmt.Errorf("unknown catalog.format %q", xmlSpec.Format)
		}
		return CatalogSpec{Format: "xml"}, nil
	}
	var customSpec struct {
		Render json.RawMessage `json:"render"`
	}
	if err := decodeStrict(raw, &customSpec); err != nil {
		return CatalogSpec{}, err
	}
	if !isPresent(customSpec.Render) {
		return CatalogSpec{}, errors.New("catalog must specify format or render hook")
	}
	h, err := parseHookMarker(customSpec.Render)
	if err != nil {
		return CatalogSpec{}, err
	}
	return CatalogSpec{Render: h}, nil
}
