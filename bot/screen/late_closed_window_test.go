package screen

import (
	"testing"

	pk "github.com/Tnze/go-mc/net/packet"
	"github.com/reallyoldfogie/mc-bot-go/bot"
	v1_21_1 "github.com/reallyoldfogie/mc-protocol-go/data/1.21.1"
	"github.com/stretchr/testify/require"
)

// Late slot packets for a window this client closed itself, found live
// 2026-12-31: the server queued an update moving a stick out of a crafting
// table's player rows before it processed our close, the client dropped it,
// and the stick stayed in GetPlayerInventory through every later /clear
// (the server counts the update as delivered, so it never resends it).

const stickID = 42

// closedTableManager holds a stick in player-inventory slot 44, seen through
// crafting-table window 5, which the client has just closed.
func closedTableManager(t *testing.T) *manager {
	t.Helper()
	table := &GenericContainer{Slots: make([]Slot, 46), ContainerSlots: 10, PlayerSlotStart: 10}
	m := &manager{
		screens:   map[int]Container{5: table},
		inventory: NewInventory(),
		stateIDs:  map[int]int32{0: 7},
		cursor:    Slot{ID: 5, Count: 2},
		slotCodec: &fakeSlotCodec{}, // every slot decodes empty
	}
	require.NoError(t, table.OnSetSlot(45, Slot{ID: stickID, Count: 1}))
	require.NoError(t, m.inventory.OnSetSlot(44, Slot{ID: stickID, Count: 1}))
	require.NoError(t, m.ForceCloseScreen(5))
	return m
}

func TestLateSetSlotForAWindowWeClosedReachesThePlayerInventory(t *testing.T) {
	m := closedTableManager(t)
	// containerID=5, stateID=9, slot=45 (player inventory slot 44), empty.
	require.NoError(t, m.OnSetSlot(pk.Packet{Data: []byte{0x05, 0x09, 0x00, 0x2d, 0x00}}))
	require.Equal(t, pk.VarInt(0), m.inventory.GetSlots()[44].Count, "the late update emptied the stick's slot")
}

func TestLateSetContentForAWindowWeClosedReachesThePlayerInventory(t *testing.T) {
	m := closedTableManager(t)
	// containerID=5, stateID=99, 46 empty slots, empty carried item.
	raw := append([]byte{0x05, 0x63, 46}, make([]byte, 47)...)
	require.NoError(t, m.onSetContentPacket(pk.Packet{Data: raw}))

	require.Equal(t, pk.VarInt(0), m.inventory.GetSlots()[44].Count, "the late full sync emptied the stick's slot")
	require.Equal(t, map[int]int32{0: 7}, m.stateIDs, "a closed window's state ID must not touch ours")
	require.Equal(t, pk.VarInt(5), m.cursor.ID, "a closed window's carried item must not overwrite our cursor")
}

// Once another window opens, the server has processed our close, so a packet
// naming the old ID can't be a late one for it and must not touch anything.
func TestClosedWindowIsForgottenWhenTheNextOneOpens(t *testing.T) {
	m := closedTableManager(t)
	require.NoError(t, m.onOpenScreen(openScreenPacket(6, 2)))
	require.NoError(t, m.OnSetSlot(pk.Packet{Data: []byte{0x05, 0x09, 0x00, 0x2d, 0x00}}))
	require.Equal(t, pk.VarInt(1), m.inventory.GetSlots()[44].Count)
}

// RequestInventoryResync sends a do-nothing click on window 0 declaring a
// state ID that differs from the server's last one, so the server answers
// with a full resend of the inventory.
func TestRequestInventoryResyncDeclaresAStaleStateID(t *testing.T) {
	for _, last := range []int32{0, 4, stateIDMask} {
		fake := &fakeSlotCodec{}
		m := &manager{c: bot.NewClient(v1_21_1.Packets{}), slotCodec: fake, inventory: NewInventory(), stateIDs: map[int]int32{0: last}}
		require.NoError(t, m.RequestInventoryResync())
		require.Equal(t, 1, fake.sendContainerClickCalls)
		require.Equal(t, 0, fake.lastWindowID, "the player inventory window")
		require.NotEqual(t, last, fake.lastStateID, "the state ID must not match the server's")
		require.GreaterOrEqual(t, fake.lastStateID, int32(0))
		require.LessOrEqual(t, fake.lastStateID, int32(stateIDMask))
		require.Equal(t, int16(-1), fake.lastSlot, "slot -1 is a no-op; -999 would throw the cursor item")
		require.Equal(t, int32(0), fake.lastMode, "PICKUP")
		require.Empty(t, fake.lastChangedSlots)
		require.Equal(t, last, m.stateIDs[0], "our own state ID is unchanged")
	}
}
