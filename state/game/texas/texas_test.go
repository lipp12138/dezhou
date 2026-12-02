package texas

import (
	"fmt"
	"io"
	"testing"

	"github.com/ratel-online/core/model"
	"github.com/ratel-online/core/network"
	"github.com/ratel-online/core/protocol"

	"github.com/ratel-online/server/consts"
	"github.com/ratel-online/server/database"
)

func TestShuffledDeck(t *testing.T) {
	deck := shuffledDeck()
	if len(deck) != 36 {
		t.Fatalf("deck has %d cards, want 36", len(deck))
	}
	seen := make(map[model.Poker]bool)
	for _, card := range deck {
		if card.Key != 1 && (card.Key < 6 || card.Key > 13) {
			t.Fatalf("unexpected card: %+v", card)
		}
		if seen[card] {
			t.Fatalf("duplicate card: %+v", card)
		}
		seen[card] = true
	}
}

func TestShowdownPayoutsForShortAllIn(t *testing.T) {
	short := &database.TexasPlayer{Bets: 75}
	deep := &database.TexasPlayer{Bets: 150}
	other := &database.TexasPlayer{Bets: 150}
	payouts := showdownPayouts([]*database.TexasPlayer{short, deep, other}, map[*database.TexasPlayer]int64{
		short: 3, deep: 2, other: 1,
	})
	if payouts[short] != 225 || payouts[deep] != 150 || payouts[other] != 0 {
		t.Fatalf("unexpected payouts: short=%d deep=%d other=%d", payouts[short], payouts[deep], payouts[other])
	}
}

type tournamentConn struct{}

func (tournamentConn) Read() (*protocol.Packet, error) { return nil, io.EOF }
func (tournamentConn) Write(protocol.Packet) error     { return nil }
func (tournamentConn) Close() error                    { return nil }
func (tournamentConn) IP() string                      { return "127.0.0.1" }

func TestTournamentKeepsChampionAtTheTable(t *testing.T) {
	connect := func(name string) *database.Player {
		t.Helper()
		player, conn, _, err := database.Connected(network.Wrapper(tournamentConn{}), &model.AuthInfo{Name: name})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { player.OfflineConn(conn) })
		return player
	}
	owner := connect("owner")
	room := database.CreateRoom(owner.ID, consts.GameTypeTexas)
	if seats := room.Info().MaxPlayers; seats != 6 {
		t.Fatalf("default seats = %d, want 6", seats)
	}
	join := func(player *database.Player) {
		t.Helper()
		if err := database.JoinRoom(room.ID, player.ID); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { database.LeaveRoom(room.ID, player.ID) })
	}
	join(owner)
	var champion *database.Player
	for i := 1; i < 6; i++ {
		champion = connect(fmt.Sprintf("player%d", i))
		join(champion)
	}
	database.SetRoomProps(room, consts.RoomPropsPlayerNum, "2")
	if seats := room.Info().MaxPlayers; seats != 6 {
		t.Fatalf("seat limit fell below the number of seated players: %d", seats)
	}
	room.Lock()
	game, err := Init(room)
	if err == nil {
		room.Game = game
		room.State = consts.RoomStateRunning
		database.SyncReady(room)
	}
	room.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	hand := game.(*database.Texas)
	<-hand.NextPlayer(hand.BBPlayer().ID).State
	watcher := connect("watcher")
	join(watcher)
	if watcher.RoomRole() != database.RoleSpectator {
		t.Fatal("player who joined during the hand did not spectate")
	}
	if hand.Pot != 225 || hand.BBPlayer().Bets != 150 || hand.SBPlayer().Bets != 75 {
		t.Fatalf("bad blinds: pot=%d, big=%d, small=%d", hand.Pot, hand.BBPlayer().Bets, hand.SBPlayer().Bets)
	}
	for _, player := range hand.Players {
		hand.Bet(player, player.Amount())
		player.Hand = model.Pokers{{Key: 6, Suit: model.Heart}, {Key: 7, Suit: model.Club}}
	}
	hand.Player(champion.ID).Hand = model.Pokers{{Key: 1, Suit: model.Spade}, {Key: 8, Suit: model.Club}}
	hand.Board = model.Pokers{{Key: 10, Suit: model.Spade}, {Key: 11, Suit: model.Spade}, {Key: 12, Suit: model.Spade}, {Key: 13, Suit: model.Spade}, {Key: 9, Suit: model.Diamond}}
	if err := settlementRound(hand); err != nil {
		t.Fatal(err)
	}
	info := room.Info()
	if info.Players != 1 || info.MaxPlayers != 1 || info.Creator != champion.ID || champion.RoomRole() != database.RoleOwner {
		t.Fatalf("bad champion table: players=%d seats=%d owner=%d champion=%d role=%s", info.Players, info.MaxPlayers, info.Creator, champion.ID, champion.RoomRole())
	}
	if champion.Points() != 12000 || owner.Points() != 0 || owner.RoomRole() != database.RoleSpectator {
		t.Fatalf("bad final points or roles: champion=%d owner=%d owner role=%s", champion.Points(), owner.Points(), owner.RoomRole())
	}
	if spectators := len(database.RoomSpectators(room.ID)); spectators != 6 {
		t.Fatalf("spectators = %d, want 6", spectators)
	}
	late := connect("late")
	join(late)
	if late.RoomRole() != database.RoleSpectator || database.Backfill(room.ID) != nil {
		t.Fatal("a spectator acquired a seat at the champion's table")
	}
	database.SetRoomProps(room, consts.RoomPropsPlayerNum, "6")
	if seats := room.Info().MaxPlayers; seats != 1 {
		t.Fatalf("seat limit changed at the champion's table: %d", seats)
	}
	if database.ReadyStatus(room, champion.ID).Required {
		t.Fatal("the last player should not have to ready")
	}
}
