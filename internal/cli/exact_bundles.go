package cli

import (
	"fmt"
	"strings"

	"paracetamol/internal/catalog"
	"paracetamol/internal/controlerr"
	"paracetamol/internal/ui"
)

type exactBundleCategory struct {
	ID          string
	Description string
}

var exactBundleCategories = []exactBundleCategory{
	{ID: "llama-cpp", Description: "llama.cpp"},
}

func categoryForExactBundle(bundle catalog.Bundle) (string, error) {
	if bundle.Application == "llama-cpp" {
		return bundle.Application, nil
	}
	return "", fmt.Errorf("exact bundle %q has no browser category", bundle.ID)
}

func exactBundlesInCategory(managed catalog.Catalog, category string) ([]catalog.Bundle, error) {
	identifiers := sortedBundleIDs(managed)
	var result []catalog.Bundle
	for _, identifier := range identifiers {
		bundle := managed.Bundles[identifier]
		actual, err := categoryForExactBundle(bundle)
		if err != nil {
			return nil, err
		}
		if actual == category {
			result = append(result, bundle)
		}
	}
	return result, nil
}

func availableExactBundleCategories(managed catalog.Catalog, application string) ([]exactBundleCategory, error) {
	if application != "" && application != "llama-cpp" {
		return nil, controlerr.Usage("application %q has no exact-bundle browser", application)
	}
	var result []exactBundleCategory
	for _, category := range exactBundleCategories {
		bundles, err := exactBundlesInCategory(managed, category.ID)
		if err != nil {
			return nil, err
		}
		if len(bundles) > 0 {
			result = append(result, category)
		}
	}
	return result, nil
}

func exactBundleDisplayID(bundle catalog.Bundle) string {
	return strings.TrimPrefix(bundle.ID, "llama-")
}

func (app *App) guidedExactBundle(managed catalog.Catalog, application string) (string, error) {
	categories, err := availableExactBundleCategories(managed, application)
	if err != nil {
		return "", err
	}
	if len(categories) == 0 {
		return "", controlerr.New("no exact bundles are available")
	}
	category := categories[0]
	bundles, err := exactBundlesInCategory(managed, category.ID)
	if err != nil {
		return "", err
	}
	terminal := app.terminal(app.Stdout)
	rows := make([][]string, 0, len(bundles))
	for _, bundle := range bundles {
		rows = append(rows, []string{terminal.Command(exactBundleDisplayID(bundle)), humanSize(managed.BundleSize(bundle)), bundle.Description})
	}
	index, err := app.promptMenuColumns(category.Description+":", rows, []ui.Column{{}, {Right: true}, {}}, "bundle selection")
	if err != nil {
		return "", err
	}
	return bundles[index].ID, nil
}

func plural(count int, singular, plural string) string {
	if count == 1 {
		return singular
	}
	return plural
}
