package main

import (
	"log"
	"net"
)

func main() {
	s := newServer()
	go s.run()
	listener, err := net.Listen("tcp", ":9999")
	if err != nil {
		log.Fatal("unable to start server : %s", err.Error())
	}

	defer listener.Close()

	log.Println("server started on :9999")

	for {
		conn, err := listener.Accept()
		if err != nil {
			log.Printf("unable to accept connection : %s", err.Error())
			continue
		}

		go s.newClient(conn)
	}
}
