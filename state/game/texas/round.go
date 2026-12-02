package texas

import (
	"bytes"
	"fmt"
	"slices"

	"github.com/ratel-online/core/util/poker"
	"github.com/ratel-online/server/consts"
	"github.com/ratel-online/server/database"
)

func nextRound(game *database.Texas) error {
	switch game.Round {
	case "start":
		return preFlopRound(game)
	case "per-flop":
		return flopRound(game)
	case "flop":
		return turnRound(game)
	case "turn":
		return riverRound(game)
	case "river":
		return settlementRound(game)
	default:
		return consts.ErrorsUnknownTexasRound
	}
}

func preFlopRound(game *database.Texas) error {
	game.Round = "per-flop"
	game.Bet(game.BBPlayer(), minimumBet)
	game.Bet(game.SBPlayer(), smallBlind)
	if len(game.Players)-game.AllIn >= 2 {
		game.MaxBetAmount = minimumBet
	}
	// The blinds set the opening price. The big blind still gets a turn to act.
	game.MaxBetPlayer = nil
	first := game.NextPlayer(game.BBPlayer().ID)

	for _, texasPlayer := range game.Players {
		player := database.GetPlayer(texasPlayer.ID)

		buf := bytes.Buffer{}
		buf.WriteString("Game starting!\n")
		fmt.Fprintf(&buf, "Your hand: %s\n", texasPlayer.Hand.TexasString())
		if game.BBPlayer().ID == player.ID {
			fmt.Fprintf(&buf, "You are big blind, bet %d automatically.\n", game.BBPlayer().Bets)
		} else {
			fmt.Fprintf(&buf, "Big blind: %s, Bet %d\n", game.BBPlayer().Name, game.BBPlayer().Bets)
		}
		if game.SBPlayer().ID == player.ID {
			fmt.Fprintf(&buf, "You are small blind, bet %d automatically.\n", game.SBPlayer().Bets)
		} else {
			fmt.Fprintf(&buf, "Small blind: %s, Bet %d\n", game.SBPlayer().Name, game.SBPlayer().Bets)
		}
		if first.ID != player.ID {
			fmt.Fprintf(&buf, "Pre-flop round, %s acts first.\n", first.Name)
		}
		_ = player.WriteString(buf.String())
	}
	first.State <- stateBet
	return nil
}

func flopRound(game *database.Texas) error {
	game.Round = "flop"
	game.MaxBetPlayer = nil
	game.Board = append(game.Board, game.Pool[1:4]...)
	game.Pool = game.Pool[4:]
	database.Broadcast(game.Room.ID, fmt.Sprintf("Flop round, board: %s\n", game.Board.TexasString()))
	firstPostFlopPlayer(game).State <- stateBet
	return nil
}

func turnRound(game *database.Texas) error {
	game.Round = "turn"
	game.MaxBetPlayer = nil
	game.Board = append(game.Board, game.Pool[1:2]...)
	game.Pool = game.Pool[2:]
	database.Broadcast(game.Room.ID, fmt.Sprintf("Turn round, board: %s\n", game.Board.TexasString()))
	firstPostFlopPlayer(game).State <- stateBet
	return nil
}

func riverRound(game *database.Texas) error {
	game.Round = "river"
	game.MaxBetPlayer = nil
	game.Board = append(game.Board, game.Pool[1:2]...)
	game.Pool = game.Pool[2:]
	database.Broadcast(game.Room.ID, fmt.Sprintf("River round, board: %s\n", game.Board.TexasString()))
	firstPostFlopPlayer(game).State <- stateBet
	return nil
}

func firstPostFlopPlayer(game *database.Texas) *database.TexasPlayer {
	if len(game.Players) == 2 {
		return game.BBPlayer()
	}
	return game.SBPlayer()
}

func settlementRound(game *database.Texas) error {
	buf := bytes.Buffer{}
	buf.WriteString("Settlement round\n")
	buf.WriteString(fmt.Sprintf("Board: %s\n", game.Board.TexasString()))

	if game.Folded == len(game.Players)-1 {
		var winner *database.TexasPlayer
		for _, player := range game.Players {
			if !player.Folded {
				winner = player
				break
			}
		}
		if winner != nil {
			winner.Add(game.Pot)
			buf.WriteString(fmt.Sprintf("Winner: %s, got all pot: %d\n", winner.Name, game.Pot))
		} else {
			buf.WriteString("All players folded\n")
		}
	} else {
		buf.WriteString("Players' hands:\n")
		scores := make(map[*database.TexasPlayer]int64)
		for _, player := range game.Players {
			if player.Folded {
				continue
			}
			faces, err := poker.ParseTexasFaces(player.Hand, game.Board)
			if err != nil {
				return err
			}
			buf.WriteString(fmt.Sprintf("%s: %s, type: %s, score: %d\n", player.Name, player.Hand.TexasString(), faces.Type, faces.Score))
			scores[player] = faces.Score
		}
		payouts := showdownPayouts(game.Players, scores)
		for _, player := range game.Players {
			if payout := payouts[player]; payout > 0 {
				player.Add(payout)
				fmt.Fprintf(&buf, "%s received %d points.\n", player.Name, payout)
			}
		}
	}

	room := game.Room
	eliminated := game.EliminateBustedPlayers()
	info := room.Info()
	for _, name := range eliminated {
		fmt.Fprintf(&buf, "%s has no points left and moved to the spectator seats.\n", name)
	}
	if len(eliminated) > 0 {
		fmt.Fprintf(&buf, "Table seats: %d. Players remaining: %d.\n", info.MaxPlayers, info.Players)
	}
	if owner := database.GetPlayer(info.Creator); owner != nil {
		if info.Players == 1 {
			fmt.Fprintf(&buf, "Champion: %s\n", owner.Name)
		} else {
			fmt.Fprintf(&buf, "Please room owner %s to start a new game\n", owner.Name)
		}
	}
	// Return every participant to the room, including players who just moved to spectate.
	database.Broadcast(room.ID, buf.String())
	room.Lock()
	room.State = consts.RoomStateWaiting
	room.Unlock()
	for _, player := range game.Players {
		player.State <- stateWaiting
	}
	return nil
}

// Each distinct stake forms a pot that only players who matched it can win.
func showdownPayouts(players []*database.TexasPlayer, scores map[*database.TexasPlayer]int64) map[*database.TexasPlayer]uint {
	levels := make([]uint, 0, len(players))
	for _, player := range players {
		if player.Bets > 0 {
			levels = append(levels, player.Bets)
		}
	}
	slices.Sort(levels)
	payouts := make(map[*database.TexasPlayer]uint)
	var previous uint
	for _, level := range slices.Compact(levels) {
		var topScore int64
		var contributors, winners []*database.TexasPlayer
		for _, player := range players {
			if player.Bets < level {
				continue
			}
			contributors = append(contributors, player)
			score, eligible := scores[player]
			if !eligible {
				continue
			}
			if len(winners) == 0 || score > topScore {
				winners = winners[:0]
				topScore = score
			}
			if score == topScore {
				winners = append(winners, player)
			}
		}
		if len(winners) == 0 {
			winners = contributors
		}
		pot := (level - previous) * uint(len(contributors))
		previous = level
		share, remainder := pot/uint(len(winners)), pot%uint(len(winners))
		for index, winner := range winners {
			payouts[winner] += share
			if uint(index) < remainder {
				payouts[winner]++
			}
		}
	}
	return payouts
}
