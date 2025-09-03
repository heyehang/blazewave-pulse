package internal

import (
	"fmt"
	"math/rand"
	"time"
)

// GenerateRandomUsername generates a random username
func GenerateRandomUsername() string {
	adjectives := []string{
		"Happy", "Clever", "Brave", "Wise", "Swift", "Bright",
		"Calm", "Eager", "Friendly", "Gentle", "Lucky", "Smart",
		"Quick", "Bold", "Kind", "Cool", "Wild", "Sweet", "Sharp", "Fast",
	}

	nouns := []string{
		"Panda", "Tiger", "Eagle", "Dolphin", "Lion", "Wolf",
		"Bear", "Fox", "Cat", "Dog", "Rabbit", "Owl", "Shark",
		"Falcon", "Dragon", "Phoenix", "Turtle", "Butterfly", "Penguin", "Koala",
	}

	rand.Seed(time.Now().UnixNano())
	adjective := adjectives[rand.Intn(len(adjectives))]
	noun := nouns[rand.Intn(len(nouns))]
	number := rand.Intn(1000)

	return fmt.Sprintf("%s%s%d", adjective, noun, number)
}

// ConstrainPosition constrains a position within bounds
func ConstrainPosition(x, y, minX, minY, maxX, maxY float64) (float64, float64) {
	constrainedX := x
	constrainedY := y

	if constrainedX < minX {
		constrainedX = minX
	} else if constrainedX > maxX {
		constrainedX = maxX
	}

	if constrainedY < minY {
		constrainedY = minY
	} else if constrainedY > maxY {
		constrainedY = maxY
	}

	return constrainedX, constrainedY
}

// CalculateDistance calculates the distance between two points
func CalculateDistance(x1, y1, x2, y2 float64) float64 {
	dx := x2 - x1
	dy := y2 - y1
	return dx*dx + dy*dy // Return squared distance for performance
}
