package dependencies

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
)

func TestFilter(t *testing.T) {
	t.Run("test empty", func(t *testing.T) {
		filter := &v1alpha1.EventDependencyFilter{}
		filtersLogicalOperator := v1alpha1.AndLogicalOperator
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Type:        testEventType,
				SpecVersion: testSpecVersion,
				Source:      testSource,
				ID:          "1",
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
				DataContentType: testContentType,
				Subject:         testSubject,
			},
			Data: []byte(`{"k": "v"}`),
		}

		pass, err := Filter(event, filter, filtersLogicalOperator)

		assert.NoError(t, err)
		assert.True(t, pass)
	})

	t.Run("test event passing", func(t *testing.T) {
		filter := &v1alpha1.EventDependencyFilter{
			Data: []v1alpha1.DataFilter{
				{
					Path:  "k",
					Type:  v1alpha1.JSONTypeString,
					Value: []string{"v"},
				},
			},
		}
		filtersLogicalOperator := v1alpha1.AndLogicalOperator

		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Type:        testEventType,
				SpecVersion: testSpecVersion,
				Source:      testSource,
				ID:          "1",
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
				DataContentType: testContentType,
				Subject:         testSubject,
			},
			Data: []byte(`{"k": "v"}`),
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.NoError(t, err)
		assert.True(t, pass)
	})

	t.Run("test event not passing", func(t *testing.T) {
		filter := &v1alpha1.EventDependencyFilter{
			Data: []v1alpha1.DataFilter{
				{
					Path:  "z",
					Type:  v1alpha1.JSONTypeString,
					Value: []string{"v"},
				},
			},
		}
		filtersLogicalOperator := v1alpha1.AndLogicalOperator
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Type:        testEventType,
				SpecVersion: testSpecVersion,
				Source:      testSource,
				ID:          "1",
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
				DataContentType: testContentType,
				Subject:         testSubject,
			},
			Data: []byte(`{"k": "v"}`),
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.Error(t, err)
		assert.False(t, pass)
	})

	t.Run("test error", func(t *testing.T) {
		filter := &v1alpha1.EventDependencyFilter{
			Time: &v1alpha1.TimeFilter{
				Start: "09:09:0",
				Stop:  testStopTime,
			},
		}
		filtersLogicalOperator := v1alpha1.AndLogicalOperator
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Type:        testEventType,
				SpecVersion: testSpecVersion,
				Source:      testSource,
				ID:          "1",
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
				DataContentType: testContentType,
				Subject:         testSubject,
			},
			Data: []byte(`{"k": "v"}`),
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.Error(t, err)
		assert.False(t, pass)
	})

	t.Run("test 'empty' filtersLogicalOperator", func(t *testing.T) {
		// ctx filter: true
		// data filter: false
		filter := &v1alpha1.EventDependencyFilter{
			Context: &v1alpha1.EventContext{
				Type:   testEventType,
				Source: testSource,
			},
			Data: []v1alpha1.DataFilter{
				{
					Path:  "k",
					Type:  v1alpha1.JSONTypeString,
					Value: []string{"z"},
				},
			},
		}
		filtersLogicalOperator := v1alpha1.EmptyLogicalOperator
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Type:        testEventType,
				SpecVersion: testSpecVersion,
				Source:      testSource,
				ID:          "1",
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
				DataContentType: testContentType,
				Subject:         testSubject,
			},
			Data: []byte(`{"k": "v"}`),
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.NoError(t, err)
		assert.False(t, pass)
	})

	t.Run("test 'empty' filtersLogicalOperator with error", func(t *testing.T) {
		// ctx filter: true
		// data filter: error (false)
		filter := &v1alpha1.EventDependencyFilter{
			Context: &v1alpha1.EventContext{
				Type:   testEventType,
				Source: testSource,
			},
			Data: []v1alpha1.DataFilter{
				{
					Path:  "z",
					Type:  v1alpha1.JSONTypeString,
					Value: []string{"v"},
				},
			},
		}
		filtersLogicalOperator := v1alpha1.EmptyLogicalOperator
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Type:        testEventType,
				SpecVersion: testSpecVersion,
				Source:      testSource,
				ID:          "1",
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
				DataContentType: testContentType,
				Subject:         testSubject,
			},
			Data: []byte(`{"k": "v"}`),
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.Error(t, err)
		assert.False(t, pass)
	})

	t.Run("test 'and' filtersLogicalOperator", func(t *testing.T) {
		// ctx filter: false
		// data filter: true
		filter := &v1alpha1.EventDependencyFilter{
			Context: &v1alpha1.EventContext{
				Type:   testEventType,
				Source: testWebhookFake,
			},
			Data: []v1alpha1.DataFilter{
				{
					Path:  "k",
					Type:  v1alpha1.JSONTypeString,
					Value: []string{"v"},
				},
			},
		}
		filtersLogicalOperator := v1alpha1.AndLogicalOperator
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Type:        testEventType,
				SpecVersion: testSpecVersion,
				Source:      testSource,
				ID:          "1",
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
				DataContentType: testContentType,
				Subject:         testSubject,
			},
			Data: []byte(`{"k": "v"}`),
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.NoError(t, err)
		assert.False(t, pass)
	})

	t.Run("test 'and' filtersLogicalOperator with error", func(t *testing.T) {
		// ctx filter: true
		// data filter: error (false)
		filter := &v1alpha1.EventDependencyFilter{
			Context: &v1alpha1.EventContext{
				Type:   testEventType,
				Source: testSource,
			},
			Data: []v1alpha1.DataFilter{
				{
					Path:  "z",
					Type:  v1alpha1.JSONTypeString,
					Value: []string{"v"},
				},
			},
		}
		filtersLogicalOperator := v1alpha1.AndLogicalOperator
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Type:        testEventType,
				SpecVersion: testSpecVersion,
				Source:      testSource,
				ID:          "1",
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
				DataContentType: testContentType,
				Subject:         testSubject,
			},
			Data: []byte(`{"k": "v"}`),
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.Error(t, err)
		assert.False(t, pass)
	})

	t.Run("test 'or' filtersLogicalOperator", func(t *testing.T) {
		// ctx filter: true
		// data filter: false
		filter := &v1alpha1.EventDependencyFilter{
			Context: &v1alpha1.EventContext{
				Type:   testEventType,
				Source: testSource,
			},
			Data: []v1alpha1.DataFilter{
				{
					Path:  "z",
					Type:  v1alpha1.JSONTypeString,
					Value: []string{"v"},
				},
			},
		}
		filtersLogicalOperator := v1alpha1.OrLogicalOperator
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Type:        testEventType,
				SpecVersion: testSpecVersion,
				Source:      testSource,
				ID:          "1",
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
				DataContentType: testContentType,
				Subject:         testSubject,
			},
			Data: []byte(`{"k": "v"}`),
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.Error(t, err)
		assert.True(t, pass)
	})

	t.Run("test 'or' filtersLogicalOperator with error", func(t *testing.T) {
		// ctx filter: true
		// data filter: error (false)
		filter := &v1alpha1.EventDependencyFilter{
			Context: &v1alpha1.EventContext{
				Type:   testEventType,
				Source: testSource,
			},
			Data: []v1alpha1.DataFilter{
				{
					Path:  "z",
					Type:  v1alpha1.JSONTypeString,
					Value: []string{"v"},
				},
			},
		}
		filtersLogicalOperator := v1alpha1.OrLogicalOperator
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Type:        testEventType,
				SpecVersion: testSpecVersion,
				Source:      testSource,
				ID:          "1",
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
				DataContentType: testContentType,
				Subject:         testSubject,
			},
			Data: []byte(`{"k": "v"}`),
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.Error(t, err)
		assert.True(t, pass)
	})

	t.Run("test 'or' filtersLogicalOperator with error keeps the pass", func(t *testing.T) {
		// ctx filter: true
		// data filter: error (false)
		filter := &v1alpha1.EventDependencyFilter{
			Context: &v1alpha1.EventContext{
				Type:   testEventType,
				Source: testSource,
			},
			Data: []v1alpha1.DataFilter{
				{
					Path:  "z",
					Type:  v1alpha1.JSONTypeString,
					Value: []string{"v"},
				},
			},
		}
		filtersLogicalOperator := v1alpha1.OrLogicalOperator
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Type:        testEventType,
				SpecVersion: testSpecVersion,
				Source:      testSource,
				ID:          "1",
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
				DataContentType: testContentType,
				Subject:         testSubject,
			},
			Data: []byte(`{"k": "v"}`),
		}

		pass, err := Filter(event, filter, filtersLogicalOperator)

		assert.Error(t, err)
		assert.True(t, pass)
	})

	t.Run("test advanced logic: (A && B) && (C && D)", func(t *testing.T) {
		// data filter: A && B == true
		// expr filter: C && D == true
		filter := &v1alpha1.EventDependencyFilter{
			DataLogicalOperator: v1alpha1.EmptyLogicalOperator, // default AND
			Data: []v1alpha1.DataFilter{
				{
					// A
					Path:  "a",
					Type:  v1alpha1.JSONTypeString,
					Value: []string{"x"},
				},
				{
					// B
					Path:  "b",
					Type:  v1alpha1.JSONTypeNumber,
					Value: []string{"10"},
				},
			},
			ExprLogicalOperator: v1alpha1.EmptyLogicalOperator, // default AND
			Exprs: []v1alpha1.ExprFilter{
				{
					// C
					Expr: testExprDHelloWorld,
					Fields: []v1alpha1.PayloadField{
						{
							Path: testPathCD,
							Name: "d",
						},
					},
				},
				{
					// D
					Expr: testExprEFalse,
					Fields: []v1alpha1.PayloadField{
						{
							Path: testPathCE,
							Name: "e",
						},
					},
				},
			},
		}
		filtersLogicalOperator := v1alpha1.EmptyLogicalOperator // default AND
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
			},
			Data: []byte(`{ "a": "x", "b": 10, "c": { "d": "hello world", "e": false } }`),
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.NoError(t, err)
		assert.True(t, pass)
	})

	t.Run("test advanced logic: (A && B) && (C && D) with error", func(t *testing.T) {
		// data filter: A && B == error (false)
		// expr filter: C && D == true
		filter := &v1alpha1.EventDependencyFilter{
			DataLogicalOperator: v1alpha1.EmptyLogicalOperator, // default AND
			Data: []v1alpha1.DataFilter{
				{
					// A
					Path:  "z",
					Type:  v1alpha1.JSONTypeString,
					Value: []string{"x"},
				},
				{
					// B
					Path:  "b",
					Type:  v1alpha1.JSONTypeNumber,
					Value: []string{"10"},
				},
			},
			ExprLogicalOperator: v1alpha1.EmptyLogicalOperator, // default AND
			Exprs: []v1alpha1.ExprFilter{
				{
					// C
					Expr: testExprDHelloWorld,
					Fields: []v1alpha1.PayloadField{
						{
							Path: testPathCD,
							Name: "d",
						},
					},
				},
				{
					// D
					Expr: `e == false"`,
					Fields: []v1alpha1.PayloadField{
						{
							Path: testPathCE,
							Name: "e",
						},
					},
				},
			},
		}
		filtersLogicalOperator := v1alpha1.EmptyLogicalOperator // default AND
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
			},
			Data: []byte(`{ "a": "x", "b": 10, "c": { "d": "hello world", "e": false } }`),
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.Error(t, err)
		assert.False(t, pass)
	})

	t.Run("test advanced logic: (A && B) || (C && D)", func(t *testing.T) {
		// data filter: A && B == true
		// expr filter: C && D == false
		filter := &v1alpha1.EventDependencyFilter{
			DataLogicalOperator: v1alpha1.AndLogicalOperator,
			Data: []v1alpha1.DataFilter{
				{
					// A
					Path:  "a",
					Type:  v1alpha1.JSONTypeString,
					Value: []string{"x"},
				},
				{
					// B
					Path:  "b",
					Type:  v1alpha1.JSONTypeNumber,
					Value: []string{"10"},
				},
			},
			ExprLogicalOperator: v1alpha1.AndLogicalOperator,
			Exprs: []v1alpha1.ExprFilter{
				{
					// C
					Expr: testExprDHelloWorld,
					Fields: []v1alpha1.PayloadField{
						{
							Path: testPathCD,
							Name: "d",
						},
					},
				},
				{
					// D
					Expr: testExprETrue,
					Fields: []v1alpha1.PayloadField{
						{
							Path: testPathCE,
							Name: "e",
						},
					},
				},
			},
		}
		filtersLogicalOperator := v1alpha1.OrLogicalOperator
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
			},
			Data: []byte(`{ "a": "x", "b": 10, "c": { "d": "hello world", "e": false } }`),
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.NoError(t, err)
		assert.True(t, pass)
	})

	t.Run("test advanced logic: (A || B) && (C || D)", func(t *testing.T) {
		// data filter: A || B == true
		// expr filter: C || D == false
		filter := &v1alpha1.EventDependencyFilter{
			DataLogicalOperator: v1alpha1.OrLogicalOperator,
			Data: []v1alpha1.DataFilter{
				{
					// A
					Path:  "a",
					Type:  v1alpha1.JSONTypeString,
					Value: []string{"x"},
				},
				{
					// B
					Path:  "b",
					Type:  v1alpha1.JSONTypeNumber,
					Value: []string{"11"},
				},
			},
			ExprLogicalOperator: v1alpha1.OrLogicalOperator,
			Exprs: []v1alpha1.ExprFilter{
				{
					// C
					Expr: testExprDHelloWorld,
					Fields: []v1alpha1.PayloadField{
						{
							Path: testPathCD,
							Name: "d",
						},
					},
				},
				{
					// D
					Expr: testExprETrue,
					Fields: []v1alpha1.PayloadField{
						{
							Path: testPathCE,
							Name: "e",
						},
					},
				},
			},
		}
		filtersLogicalOperator := v1alpha1.AndLogicalOperator
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
			},
			Data: []byte(`{ "a": "x", "b": 10, "c": { "d": "hello world", "e": false } }`),
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.NoError(t, err)
		assert.True(t, pass)
	})

	t.Run("filtersLogicalOperator == 'or' with only a subset of filters specified", func(t *testing.T) {
		filter := &v1alpha1.EventDependencyFilter{
			Exprs: []v1alpha1.ExprFilter{
				{
					Expr: `A == "not-valid"`, // this will evaluate to false
					Fields: []v1alpha1.PayloadField{
						{
							Path: testPathAB,
							Name: "A",
						},
					},
				},
			},
			Data: []v1alpha1.DataFilter{ // these evaluate to false
				{
					Path:  "a.d.e.f",
					Type:  "string",
					Value: []string{"not-valid"},
				},
				{
					Path:  "a.h.i",
					Type:  "string",
					Value: []string{"not-valid", "not-valid-2"},
				},
			},
		}

		eventDataBytes, err := json.Marshal(map[string]interface{}{
			"a": map[string]interface{}{
				"b": "c",
				"d": map[string]interface{}{
					"e": map[string]interface{}{
						"f": "g",
					},
				},
				"h": map[string]interface{}{
					"i": "j",
				},
			},
		})

		assert.NoError(t, err)

		// should return false because the two filters above evaluate to false
		filtersLogicalOperator := v1alpha1.OrLogicalOperator

		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
			},
			Data: eventDataBytes,
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.NoError(t, err)
		assert.False(t, pass)
	})

	t.Run("test advanced logic: (A || B) || (C || D)", func(t *testing.T) {
		// data filter: A || B == false
		// expr filter: C || D == true
		filter := &v1alpha1.EventDependencyFilter{
			DataLogicalOperator: v1alpha1.OrLogicalOperator,
			Data: []v1alpha1.DataFilter{
				{
					// A
					Path:  "a",
					Type:  v1alpha1.JSONTypeString,
					Value: []string{"y"},
				},
				{
					// B
					Path:  "b",
					Type:  v1alpha1.JSONTypeNumber,
					Value: []string{"11"},
				},
			},
			ExprLogicalOperator: v1alpha1.OrLogicalOperator,
			Exprs: []v1alpha1.ExprFilter{
				{
					// C
					Expr: testExprDHelloWorld,
					Fields: []v1alpha1.PayloadField{
						{
							Path: testPathCD,
							Name: "d",
						},
					},
				},
				{
					// D
					Expr: testExprEFalse,
					Fields: []v1alpha1.PayloadField{
						{
							Path: testPathCE,
							Name: "e",
						},
					},
				},
			},
		}
		filtersLogicalOperator := v1alpha1.OrLogicalOperator
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
			},
			Data: []byte(`{ "a": "x", "b": 10, "c": { "d": "hello world", "e": false } }`),
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.NoError(t, err)
		assert.True(t, pass)
	})

	t.Run("test advanced logic: (A && B) || (C || D)", func(t *testing.T) {
		// data filter: A && B == true
		// expr filter: C || D == false
		filter := &v1alpha1.EventDependencyFilter{
			DataLogicalOperator: v1alpha1.AndLogicalOperator,
			Data: []v1alpha1.DataFilter{
				{
					// A
					Path:  "a",
					Type:  v1alpha1.JSONTypeString,
					Value: []string{"x"},
				},
				{
					// B
					Path:  "b",
					Type:  v1alpha1.JSONTypeNumber,
					Value: []string{"10"},
				},
			},
			ExprLogicalOperator: v1alpha1.OrLogicalOperator,
			Exprs: []v1alpha1.ExprFilter{
				{
					// C
					Expr: testExprDHelloEverybody,
					Fields: []v1alpha1.PayloadField{
						{
							Path: testPathCD,
							Name: "d",
						},
					},
				},
				{
					// D
					Expr: testExprETrue,
					Fields: []v1alpha1.PayloadField{
						{
							Path: testPathCE,
							Name: "e",
						},
					},
				},
			},
		}
		filtersLogicalOperator := v1alpha1.OrLogicalOperator
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
			},
			Data: []byte(`{ "a": "x", "b": 10, "c": { "d": "hello world", "e": false } }`),
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.NoError(t, err)
		assert.True(t, pass)
	})

	t.Run("test advanced logic: (A || B) || (C && D)", func(t *testing.T) {
		// data filter: A || B == true
		// expr filter: C && D == false
		filter := &v1alpha1.EventDependencyFilter{
			DataLogicalOperator: v1alpha1.OrLogicalOperator,
			Data: []v1alpha1.DataFilter{
				{
					// A
					Path:  "a",
					Type:  v1alpha1.JSONTypeString,
					Value: []string{"x"},
				},
				{
					// B
					Path:  "b",
					Type:  v1alpha1.JSONTypeNumber,
					Value: []string{"11"},
				},
			},
			ExprLogicalOperator: v1alpha1.AndLogicalOperator,
			Exprs: []v1alpha1.ExprFilter{
				{
					// C
					Expr: testExprDHelloEverybody,
					Fields: []v1alpha1.PayloadField{
						{
							Path: testPathCD,
							Name: "d",
						},
					},
				},
				{
					// D
					Expr: testExprEFalse,
					Fields: []v1alpha1.PayloadField{
						{
							Path: testPathCE,
							Name: "e",
						},
					},
				},
			},
		}
		filtersLogicalOperator := v1alpha1.OrLogicalOperator
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
			},
			Data: []byte(`{ "a": "x", "b": 10, "c": { "d": "hello world", "e": false } }`),
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.NoError(t, err)
		assert.True(t, pass)
	})

	t.Run("test advanced logic: (A && B) && (C || D)", func(t *testing.T) {
		// data filter: A && B == false
		// expr filter: C || D == false
		filter := &v1alpha1.EventDependencyFilter{
			DataLogicalOperator: v1alpha1.AndLogicalOperator,
			Data: []v1alpha1.DataFilter{
				{
					// A
					Path:  "a",
					Type:  v1alpha1.JSONTypeString,
					Value: []string{"x"},
				},
				{
					// B
					Path:  "b",
					Type:  v1alpha1.JSONTypeNumber,
					Value: []string{"11"},
				},
			},
			ExprLogicalOperator: v1alpha1.OrLogicalOperator,
			Exprs: []v1alpha1.ExprFilter{
				{
					// C
					Expr: testExprDHelloEverybody,
					Fields: []v1alpha1.PayloadField{
						{
							Path: testPathCD,
							Name: "d",
						},
					},
				},
				{
					// D
					Expr: testExprETrue,
					Fields: []v1alpha1.PayloadField{
						{
							Path: testPathCE,
							Name: "e",
						},
					},
				},
			},
		}
		filtersLogicalOperator := v1alpha1.AndLogicalOperator
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
			},
			Data: []byte(`{ "a": "x", "b": 10, "c": { "d": "hello world", "e": false } }`),
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.NoError(t, err)
		assert.False(t, pass)
	})

	t.Run("test advanced logic: (A || B) && (C && D)", func(t *testing.T) {
		// data filter: A || B == true
		// expr filter: C && D == error (false)
		filter := &v1alpha1.EventDependencyFilter{
			DataLogicalOperator: v1alpha1.OrLogicalOperator,
			Data: []v1alpha1.DataFilter{
				{
					// A
					Path:  "a",
					Type:  v1alpha1.JSONTypeString,
					Value: []string{"x"},
				},
				{
					// B
					Path:  "b",
					Type:  v1alpha1.JSONTypeNumber,
					Value: []string{"10"},
				},
			},
			ExprLogicalOperator: v1alpha1.AndLogicalOperator,
			Exprs: []v1alpha1.ExprFilter{
				{
					// C
					Expr: `f == "hello world"`,
					Fields: []v1alpha1.PayloadField{
						{
							Path: "c.f",
							Name: "f",
						},
					},
				},
				{
					// D
					Expr: testExprEFalse,
					Fields: []v1alpha1.PayloadField{
						{
							Path: testPathCE,
							Name: "e",
						},
					},
				},
			},
		}
		filtersLogicalOperator := v1alpha1.AndLogicalOperator
		now := time.Now().UTC()
		event := &v1alpha1.Event{
			Context: &v1alpha1.EventContext{
				Time: metav1.Time{
					Time: time.Date(now.Year(), now.Month(), now.Day(), 16, 36, 34, 0, time.UTC),
				},
			},
			Data: []byte(`{ "a": "x", "b": 10, "c": { "d": "hello world", "e": false } }`),
		}

		pass, err := filterEvent(filter, filtersLogicalOperator, event)

		assert.Error(t, err)
		assert.False(t, pass)
	})
}
