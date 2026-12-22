package uid

import gonanoid "github.com/matoous/go-nanoid/v2"

const alphabet = "23456789abcdefghjkmnpqrstuvwxyz"
const length = 16

func New() (string, error) {
	return gonanoid.Generate(alphabet, length)
}
