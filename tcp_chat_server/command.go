package main

type commandId int

const (
	CMD_NICK commandId = iota
	CMD_JOIN
	CMD_ROOMS
	CMD_MSGS
	CMD_QUIT
)

type command struct {
	id     commandId
	client *client
	args   []string
}
