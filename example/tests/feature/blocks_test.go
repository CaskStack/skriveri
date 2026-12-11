package feature_test

import (
	"testing"

	"app/tests"
)

func TestTheAboutPageRendersItsBlocksInOrder(t *testing.T) {
	client := tests.New(t)

	client.Get("/about").
		AssertOK().
		AssertViewIs("pages.show").
		AssertSee("Every section below this text is a").
		AssertSee(`<section class="block block-quote">`).
		AssertSee("Content should live in plain files").
		AssertSee("The Skriveri design notes").
		AssertSee(`<section class="block block-facts">`).
		AssertSee("Skriveri at a glance").
		AssertSee("<dt>Framework</dt>").
		AssertSee("<dd>Laravel Go</dd>").
		AssertSee("<dt>Storage</dt>").
		AssertSee("<dt>Views</dt>")
	// A block switched off in the file never reaches the page.
	client.Get("/about").AssertOK().AssertDontSee("This block is switched off")
}
