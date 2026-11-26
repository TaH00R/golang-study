package main

import (
	"fmt"
	"log"
	"net"
	"strings"
)

type server struct {
	rooms    map[string]*room
	commands chan command
}

func newServer() *server {
	return &server{
		rooms:    make(map[string]*room),
		commands: make(chan command),
	}
}

func (s *server) run() {
	for cmd := range s.commands {
		switch cmd.id {
		case CMD_NICK:
			s.nick(cmd.client, cmd.args)
		case CMD_JOIN:
			s.join(cmd.client, cmd.args)
		case CMD_ROOMS:
			s.listRooms(cmd.client)
		case CMD_MSGS:
			s.msgs(cmd.client, cmd.args)
		case CMD_QUIT:
			s.quit(cmd.client)
		}
	}
}

func (s *server) newClient(conn net.Conn) {
	log.Printf("new client has connected : %s", conn.RemoteAddr().String())

	c := &client{
		conn:     conn,
		nick:     "unknown_user",
		commands: s.commands,
	}

	c.readInput()
}

func (s *server) nick(c *client, args []string) {
	if len(args) < 2 {
		log.Printf("usage: /nick <nickname>")
		return
	}
	c.nick = args[1]
	c.conn.Write([]byte("your nick is now " + c.nick + "\n"))
}

func (s *server) join(c *client, args []string) {
	if len(args) < 2 {
		log.Printf("usage: /join <room>")
		return
	}
	roomName := args[1]
	r, exists := s.rooms[roomName]
	if !exists {
		r = &room{
			name:    roomName,
			members: make(map[net.Addr]*client),
		}
		s.rooms[roomName] = r
	}
	r.members[c.conn.RemoteAddr()] = c

	s.quitCurrentRoom(c)

	c.room = r
	c.conn.Write([]byte("you have joined room " + r.name + "\n"))

	r.broadcast(c, fmt.Sprintf("%s has joined the room", c.nick))
	c.msg(fmt.Sprintf("welcome to %s", r.name))
}

func (s *server) listRooms(c *client) {
	var rooms []string
	for name := range s.rooms {
		rooms = append(rooms, name)
	}
	c.msg(fmt.Sprintf("available rooms: %s", strings.Join(rooms, ", ")))
}

func (s *server) msgs(c *client, args []string) {
	if c.room == nil {
		c.err(fmt.Errorf("you are not in a room"))
		return
	}

	c.room.broadcast(c, c.nick+": "+strings.Join(args[1:], " "))
}

func (s *server) quit(c *client) {
	log.Printf("client has disconnected : %s", c.conn.RemoteAddr().String())
	s.quitCurrentRoom(c)
	c.conn.Close()
}

func (s *server) quitCurrentRoom(c *client) {
	if c.room != nil {
		delete(c.room.members, c.conn.RemoteAddr())
		c.room.broadcast(c, c.nick+" has left the room")
		c.room = nil
	}
}
