package dining

import (
	"sort"
	"strings"
)

// Menu mirrors wso-go's dining.json (and its dated menus/*.json snapshots)
type Menu struct {
	Vendors map[string]Vendor `json:"vendors"`
}

type Vendor struct {
	Name  string          `json:"name"`
	Meals map[string]Meal `json:"meals"`
}

type Meal struct {
	Name    string            `json:"name"`
	Courses map[string]Course `json:"courses"`
}

type Course struct {
	Name  string `json:"name"`
	Items []Item `json:"items"`
}

type Item struct {
	Name string `json:"name"`
}

// Halls shown on the homepage dining table
var halls = map[string]bool{"driscoll": true, "mission": true, "whitmans": true}

var skippedMeals = map[string]bool{"late-night": true}

// Stations that carry the meal's main dishes
var mainStations = map[string]bool{
	"Entrees":       true,
	"Main Line":     true,
	"Daily Special": true,
	"Grill":         true,
}

// Stations whose dishes change day to day but aren't the headline
var sideStations = map[string]bool{
	"Sides":       true,
	"Soups":       true,
	"BYO Station": true,
	"GF Line":     true,
}

// Items served at nearly every meal of their kind, from Nov-Dec 2026 menus
var staples = map[string]bool{
	"Scrambled Eggs":                   true,
	"Homefries":                        true,
	"Breakfast Oatmeal":                true,
	"Apple Compote":                    true,
	"Blueberry Compote":                true,
	"Clean Garden Salad":               true,
	"Clean Maple Balsamic Vinaigrette": true,
	"Clean Citrus Dressing":            true,
	"CLEAN Sauteed Greens":             true,
	"Cooked White Rice":                true,
	"Cooked Jasmine Rice":              true,
	"Cooked Brown Rice":                true,
	"Steamed Broccoli":                 true,
	"Little Leaf Lettuce":              true,
	"Diced Tomato":                     true,
	"Sliced Mushrooms":                 true,
	"Halal Chicken Sausage":            true,
	"Halal Beef Bacon Strips":          true,
	"Pork Sausage Breakfast Patty":     true,
	"Pork Sausage Patty":               true,
	"Pork Bacon Layout Strips":         true,
	"Sliced Pork Bacon":                true,
	"CLEAN Pork Bacon Strips":          true,
	"CLEAN Pork Sausage Patty":         true,
	"Chia Pudding":                     true,
	"Fresh Mixed Apples":               true,
	"Fresh Banana":                     true,
}

// Selection is what the model sees for one hall's meal
type Selection struct {
	Hall  string
	Meal  string
	Mains []string
	Sides []string
}

// Select picks summarizable meals and their non-staple dishes, sorted by hall then meal
func Select(m Menu) []Selection {
	var out []Selection
	for hall, v := range m.Vendors {
		if !halls[hall] {
			continue
		}
		for meal, ml := range v.Meals {
			if skippedMeals[meal] {
				continue
			}
			s := Selection{Hall: hall, Meal: meal}
			for _, station := range sortedKeys(ml.Courses) {
				dst := &s.Sides
				if mainStations[station] {
					dst = &s.Mains
				} else if !sideStations[station] {
					continue
				}
				for _, it := range ml.Courses[station].Items {
					name := cleanName(it.Name)
					if name != "" && !staples[name] && !strings.HasPrefix(name, "MPK ") && !contains(s.Mains, name) && !contains(s.Sides, name) {
						*dst = append(*dst, name)
					}
				}
			}
			if len(s.Mains)+len(s.Sides) > 0 {
				out = append(out, s)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Hall != out[j].Hall {
			return out[i].Hall < out[j].Hall
		}
		return out[i].Meal < out[j].Meal
	})
	return out
}

// cleanName drops menu-system noise: stray quotes and a trailing " V" vegan marker
func cleanName(s string) string {
	s = strings.Trim(strings.TrimSpace(s), "`'\"")
	s = strings.TrimSuffix(s, " V")
	return strings.Join(strings.Fields(s), " ")
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
