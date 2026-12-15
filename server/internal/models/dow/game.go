package dow

import (
	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/server/internal/models"
)

func CreateGame() models.Game {
	return models.CreateMainGame(
		game.DoW,
		&models.CreateMainGameOpts{
			BattleServer: &models.BattleServerOpts{
				OobPort: true,
				Name:    "null",
			},
		},
	)
}
