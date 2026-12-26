package gokeenrestapi

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/noksa/gokeenapi/internal/gokeenspinner"
	"github.com/noksa/gokeenapi/pkg/gokeenrestapimodels"
)

type keeneticComponents struct {
}

var (
	Components keeneticComponents
)

// GetAllComponents retrieves all components available on keenetic (installed or not)
func (*keeneticComponents) GetAllComponents() (gokeenrestapimodels.RciComponentsList, error) {
	var result gokeenrestapimodels.RciComponentsList
	err := gokeenspinner.WrapWithSpinner("Fetching components", func() error {
		client, err := Common.GetApiClient()
		if err != nil {
			return err
		}
		response, err := client.R().SetBody("{}").Post("/rci/components/list")
		if err != nil {
			return err
		}
		if response == nil {
			return errors.New("no response from keenetic api")
		}
		if !response.IsSuccess() {
			return fmt.Errorf("router returned HTTP %d", response.StatusCode())
		}
		body := response.Body()
		if len(body) == 0 {
			return errors.New("empty response body")
		}
		if err := json.Unmarshal(body, &result); err != nil {
			return fmt.Errorf("invalid catalog JSON: %w", err)
		}
		if len(result.Component) == 0 {
			return errors.New("expected a non-empty component object")
		}
		return nil
	})
	if err != nil {
		return gokeenrestapimodels.RciComponentsList{}, fmt.Errorf("failed to fetch component list: %w", err)
	}
	return result, nil
}
