package network_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ratel-online/server/network"
)

func TestTexasBettingThroughClient(t *testing.T) {
	addr := fmt.Sprintf("127.0.0.1:%d", freePort(t))
	server := network.NewTcpServer(addr)
	go func() { _ = server.Serve() }()
	time.Sleep(200 * time.Millisecond)

	owner := dial(t, addr, "texasOwner")
	defer owner.conn.Close()
	waitFor(t, owner, "1.Join")
	owner.send("2")
	waitFor(t, owner, "5.德州扑克")
	owner.send("5")
	created := waitFor(t, owner, "Create room successful")
	_, roomID, ok := strings.Cut(created, "id : ")
	if !ok {
		t.Fatalf("missing room ID: %q", created)
	}
	joinRoom := func(player *testClient) {
		t.Helper()
		waitFor(t, player, "1.Join")
		player.send("1")
		waitFor(t, player, "ID")
		player.send(strings.TrimSpace(roomID))
	}
	small := dial(t, addr, "texasSmall")
	defer small.conn.Close()
	joinRoom(small)
	waitFor(t, owner, "joined room!")
	owner.send("s")
	waitFor(t, owner, "You are big blind, bet 150 automatically.")
	waitFor(t, small, "You are small blind, bet 75 automatically.")
	waitFor(t, small, "To call: 75. Minimum amount for raise: 225.")
	for _, message := range []string{"hello", "这手牌有意思", "fold 是什么意思"} {
		small.send(message)
		waitFor(t, owner, "say: "+message)
		waitFor(t, small, "What do you want to do?")
	}
	small.send("another message")
	waitFor(t, small, "Chat throttled")
	waitFor(t, small, "What do you want to do?")
	small.send("raise 224")
	waitFor(t, small, "Minimum amount for raise is 225")
	waitFor(t, small, "What do you want to do?")
	small.send("call")
	waitFor(t, owner, "To call: 0. Minimum amount for raise: 150.")
	owner.send("check")

	waitFor(t, owner, "Flop round")
	waitFor(t, owner, "To call: 0. Minimum amount for raise: 150.")
	owner.send("raise 149")
	waitFor(t, owner, "Minimum amount for raise is 150")
	waitFor(t, owner, "What do you want to do?")
	owner.send("raise 150")
	waitFor(t, small, "To call: 150. Minimum amount for raise: 300.")
	small.send("fold")
	waitFor(t, owner, "Settlement round")

	newPlayer := dial(t, addr, "texasThird")
	defer newPlayer.conn.Close()
	joinRoom(newPlayer)
	waitFor(t, newPlayer, "room current has 3 players")
	owner.send("s")
	waitFor(t, owner, "You are small blind, bet 75 automatically.")
	waitFor(t, small, "You are big blind, bet 150 automatically.")
	waitFor(t, newPlayer, "To call: 150. Minimum amount for raise: 300.")

	spectator := dial(t, addr, "texasWatch")
	defer spectator.conn.Close()
	joinRoom(spectator)
	waitFor(t, spectator, "You joined as a spectator.")

	newPlayer.send("call")
	waitFor(t, owner, "To call: 75. Minimum amount for raise: 225.")
	owner.send("call")
	waitFor(t, small, "To call: 0. Minimum amount for raise: 150.")
	small.send("check")
	waitFor(t, owner, "Flop round")
	waitFor(t, owner, "To call: 0. Minimum amount for raise: 150.")
}
