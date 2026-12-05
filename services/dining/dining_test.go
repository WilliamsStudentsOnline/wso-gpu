package dining

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/WilliamsStudentsOnline/wso-gpu/lib/llm"
	"github.com/stretchr/testify/assert"
)

func items(names ...string) Course {
	c := Course{}
	for _, n := range names {
		c.Items = append(c.Items, Item{Name: n})
	}
	return c
}

func TestSelectFiltersHallsMealsAndStations(t *testing.T) {
	menu := Menu{Vendors: map[string]Vendor{
		"driscoll": {Meals: map[string]Meal{
			"dinner": {Courses: map[string]Course{
				"Entrees":    items("Halal Jerk Chicken", "Spicy Coconut Tofu"),
				"Sides":      items("Sweet Potato Fries", "Cooked White Rice V"),
				"Bakeshop":   items("Tres Leches Cake"),
				"Extra Zone": items("Cooked Penne Pasta"),
			}},
		}},
		"whitmans": {Meals: map[string]Meal{
			"late-night": {Courses: map[string]Course{"LN Grill": items("Hot Dogs")}},
			"breakfast":  {Courses: map[string]Course{"Waffle Station": items("Ranch Dressing")}},
		}},
		"t-bar-cafe": {Meals: map[string]Meal{
			"lunch": {Courses: map[string]Course{
				"Hot Line Special": items("Beef Meatloaf"),
				"Soups":            items("Chicken Noodle Cafe Soup"),
				"Sandwich":         items("Turkey on Wheatberry"),
			}},
		}},
		"lees-snack-bar": {Meals: map[string]Meal{
			"lunch": {Courses: map[string]Course{"Sides": items("Curly Fries")}},
		}},
	}}

	assert.Equal(t, []Selection{{
		Hall:  "driscoll",
		Meal:  "dinner",
		Mains: []string{"Halal Jerk Chicken", "Spicy Coconut Tofu"},
		Sides: []string{"Sweet Potato Fries", "Cooked White Rice"},
	}, {
		Hall:  "t-bar-cafe",
		Meal:  "lunch",
		Mains: []string{"Beef Meatloaf"},
		Sides: []string{"Chicken Noodle Soup"},
	}}, Select(menu))
}

func TestCleanName(t *testing.T) {
	assert.Equal(t, "Chili Crisp Hummus", cleanName(" Chili Crisp  Hummus` "))
	assert.Equal(t, "Steamed Corn", cleanName("Steamed Corn V"))
	assert.Equal(t, "Mac & Cheese", cleanName("Mac & Cheese RTE"))
	assert.Equal(t, "Halal Chicken Thighs", cleanName("MPK Halal Chicken Thighs"))
	assert.Equal(t, "Corn Chowder Soup", cleanName("Corn Chowder Cafe Soup"))
}

func fakeOllama(t *testing.T, replies ...string) (*llm.Client, *[][]llm.Message) {
	var seen [][]llm.Message
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.ChatRequest
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		seen = append(seen, req.Messages)
		content, _ := json.Marshal(map[string]string{"summary": replies[len(seen)-1]})
		json.NewEncoder(w).Encode(map[string]any{"message": llm.Message{Role: "assistant", Content: string(content)}})
	}))
	t.Cleanup(srv.Close)
	return llm.New(srv.URL), &seen
}

var sel = Selection{
	Meal:  "breakfast",
	Mains: []string{"Strawberry Pancakes", "Egg McWilliams", "Smothered Beef & Pork Umami Burgers"},
}

func TestSummarizeAcceptsMenuWordsAndClips(t *testing.T) {
	c, seen := fakeOllama(t, "Umami Burger, Strawb Pancakes.")
	got, err := Summarizer{LLM: c}.Summarize(context.Background(), sel)
	assert.NoError(t, err)
	assert.Equal(t, "Umami Burger, Strawb Pancakes", got)
	assert.Len(t, *seen, 1)
}

func TestSummarizeRetriesTruncatedWord(t *testing.T) {
	c, seen := fakeOllama(t, "Pancakes, Egg McM", "Pancakes, Egg McWilliams")
	got, err := Summarizer{LLM: c}.Summarize(context.Background(), sel)
	assert.NoError(t, err)
	assert.Equal(t, "Pancakes, Egg McWilliams", got)
	assert.Contains(t, (*seen)[1][3].Content, `"mcm"`)
}

func TestSummarizeFailsWhenRetryStillInvented(t *testing.T) {
	c, _ := fakeOllama(t, "Pancakes, Egg McM", "Fluffy Pancakes")
	_, err := Summarizer{LLM: c}.Summarize(context.Background(), sel)
	assert.Error(t, err)
}

func TestSummarizeKeepsShorterOfLongRetry(t *testing.T) {
	long := "Strawberry Pancakes, Smothered Beef & Pork Umami Burgers"
	c, _ := fakeOllama(t, long, "Strawberry Pancakes, Egg McWilliams, Smothered Beef Umami Burgers")
	got, err := Summarizer{LLM: c}.Summarize(context.Background(), sel)
	assert.NoError(t, err)
	assert.Equal(t, long, got)

	c, _ = fakeOllama(t, long, "Pancakes, Umami Burgers")
	got, err = Summarizer{LLM: c}.Summarize(context.Background(), sel)
	assert.NoError(t, err)
	assert.Equal(t, "Pancakes, Umami Burgers", got)
}

func TestParseReply(t *testing.T) {
	assert.Equal(t, "Halal Chicken, Tofu", parseReply(`{"summary":"Halal Chicken, Tofu."}`))
	assert.Equal(t, "Halal Chicken, Tofu", parseReply("Summary: \"Halal Chicken, Tofu\"\n\nextra"))
}
