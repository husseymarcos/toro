package factories

import (
	"go.laravel.com/factory"

	"app/models"
)

var Shoe = factory.New(func(fake *factory.Faker) models.Shoe {
	return models.Shoe{
		Name:            fake.Pick("Nike Pegasus 41", "Adidas Adizero Boston 12", "Hoka Clifton 10", "Saucony Kinvara 15"),
		StartKM:         fake.Float(0, 300),
		ClientUpdatedAt: fake.Now(),
	}
})
