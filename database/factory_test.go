package database

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

type TestUser struct {
	Name  string `gorm:"type:varchar(100)"`
	Email string `gorm:"type:varchar(100)"`
	ID    uint   `gorm:"primaryKey"`
}

func userGenerator() *TestUser {
	return &TestUser{
		Name:  "John Doe",
		Email: "johndoe@example.org",
	}
}

func TestFactory(t *testing.T) {
	t.Run("New", func(t *testing.T) {
		factory := NewFactory(userGenerator)

		if !assert.NotNil(t, factory) {
			return
		}
		assert.Nil(t, factory.override)
	})

	t.Run("Generate", func(t *testing.T) {
		factory := NewFactory(userGenerator)

		records := factory.Generate(3)
		expected := []*TestUser{
			userGenerator(),
			userGenerator(),
			userGenerator(),
		}
		assert.Equal(t, expected, records)

		records = factory.Generate(0)
		assert.Equal(t, []*TestUser{}, records)
	})

	t.Run("Override", func(t *testing.T) {
		factory := NewFactory(userGenerator)
		factory.Override(&TestUser{Name: "name override"})

		records := factory.Generate(1)
		expected := []*TestUser{{
			Name:  "name override",
			Email: "johndoe@example.org",
		}}
		assert.Equal(t, expected, records)
	})
}
