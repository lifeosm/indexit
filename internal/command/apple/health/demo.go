package health

import (
	"context"
	"errors"
)

var demoSamples = []sample{
	{ID: "h1", Family: "quantity", Type: "HKQuantityTypeIdentifierHeartRate", Metric: "HeartRate",
		Start: "2026-06-03T02:00:00+03:00", End: "2026-06-03T02:00:00+03:00", Value: "59", Unit: "count/min", Origin: "demo-watch"},
	{ID: "h2", Family: "quantity", Type: "HKQuantityTypeIdentifierHeartRate", Metric: "HeartRate",
		Start: "2026-06-03T02:05:00+03:00", End: "2026-06-03T02:05:00+03:00", Value: "63", Unit: "count/min", Origin: "demo-watch"},
	{ID: "h3", Family: "quantity", Type: "HKQuantityTypeIdentifierBodyMass", Metric: "BodyMass",
		Start: "2026-06-03T07:00:00+03:00", End: "2026-06-03T07:00:00+03:00", Value: "71.4", Unit: "kg", Origin: "demo-scale"},
	{ID: "h4", Family: "category", Type: "HKCategoryTypeIdentifierSleepAnalysis", Metric: "SleepAnalysis",
		Start: "2026-06-02T23:30:00+03:00", End: "2026-06-03T01:00:00+03:00", Value: "asleepCore", Origin: "demo-watch"},
	{ID: "h5", Family: "category", Type: "HKCategoryTypeIdentifierSleepAnalysis", Metric: "SleepAnalysis",
		Start: "2026-06-03T01:00:00+03:00", End: "2026-06-03T02:30:00+03:00", Value: "asleepDeep", Origin: "demo-watch"},
}

func scanDemo(ctx context.Context, f filters, visit func(sample) error) error {
	count := 0
	for _, s := range demoSamples {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !f.match(s) {
			continue
		}
		if err := visit(s); err != nil {
			return err
		}
		count++
		if f.id != "" || count == f.limit {
			return nil
		}
	}
	if f.id != "" {
		return errors.New("no matching demo Health sample for --id")
	}
	return nil
}
