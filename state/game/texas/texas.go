package texas

import (
	"time"

	"github.com/ratel-online/core/log"
	"github.com/ratel-online/server/consts"
	"github.com/ratel-online/server/database"
)

var (
	stateBet     = 1
	stateWaiting = 2
)

type Texas struct{}

func (g *Texas) Next(player *database.Player) (consts.StateID, error) {
	room := database.GetRoom(player.RoomIDOf())
	if room == nil {
		return 0, player.WriteError(consts.ErrorsExist)
	}
	room.Lock()
	game, isTexas := room.Game.(*database.Texas)
	running := room.State == consts.RoomStateRunning
	room.Unlock()
	if !running || !isTexas {
		return consts.StateWaiting, nil
	}
	texasPlayer := game.Player(player.ID)
	if texasPlayer == nil {
		return consts.StateWaiting, nil
	}

	for {
		select {
		case state, ok := <-texasPlayer.State:
			if !ok {
				return 0, consts.ErrorsChanClosed
			}
			if player.HandBackIfRetired(texasPlayer.State, state) {
				return 0, consts.ErrorsChanClosed
			}
			switch state {
			case stateBet:
				err := bet(player, game)
				if err != nil {
					log.Error(err)
					return 0, err
				}
			case stateWaiting:
				return consts.StateWaiting, nil
			default:
				return 0, consts.ErrorsChanClosed
			}
		case <-time.After(5 * time.Second):
			// 防止通道阻塞导致的死锁
			return 0, consts.ErrorsTimeout
		}
	}
}

func (*Texas) Exit(player *database.Player) consts.StateID {
	return consts.StateHome
}
