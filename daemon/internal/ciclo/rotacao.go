package ciclo

import "context"

type chaveRotacao struct{}

// ComRotacao marca o contexto de uma criação que SUBSTITUI a sessão oldID (plano 91.3): a sessão nova nasce antes de a antiga
// ser encerrada (se a nova falhar, a antiga fica), então a antiga ainda conta como executora viva do plano e do limite de
// filhas. Com a marca, essa sessão não impede a nova.
func ComRotacao(ctx context.Context, oldID string) context.Context {
	return context.WithValue(ctx, chaveRotacao{}, oldID)
}

// SubstituiDe devolve o id da sessão que a criação do contexto substitui ("" = criação comum).
func SubstituiDe(ctx context.Context) string {
	s, _ := ctx.Value(chaveRotacao{}).(string)
	return s
}
