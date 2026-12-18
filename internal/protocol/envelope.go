// Package protocol implementa o envelope de mensagens da malha
// (docs/protocolo.md §1): todo payload é protobuf com tipo + versão.
package protocol

import (
	"fmt"

	"google.golang.org/protobuf/proto"

	pb "stahc/internal/protocol/pb"
)

// NewEnvelope monta um envelope para uma mensagem protobuf específica.
// O payload é serializado com proto.Marshal; msgID deve ser uuid (use NewMsgID).
func NewEnvelope(tipo pb.MessageType, versao uint32, msg proto.Message, msgID string) (*pb.Envelope, error) {
	payload, err := proto.Marshal(msg)
	if err != nil {
		return nil, fmt.Errorf("marshal payload: %w", err)
	}
	return &pb.Envelope{
		Tipo:    tipo,
		Versao:  versao,
		Payload: payload,
		MsgId:   msgID,
	}, nil
}

// Marshal serializa o envelope para o fio.
func Marshal(env *pb.Envelope) ([]byte, error) {
	return proto.Marshal(env)
}

// Unmarshal desserializa um envelope.
func Unmarshal(raw []byte) (*pb.Envelope, error) {
	env := &pb.Envelope{}
	if err := proto.Unmarshal(raw, env); err != nil {
		return nil, fmt.Errorf("envelope mal formado: %w", err)
	}
	return env, nil
}

// DecodePayload desserializa o payload do envelope no tipo esperado.
func DecodePayload[T proto.Message](env *pb.Envelope, out T) error {
	if err := proto.Unmarshal(env.Payload, out); err != nil {
		return fmt.Errorf("payload tipo %s v%d: %w", env.Tipo, env.Versao, err)
	}
	return nil
}
