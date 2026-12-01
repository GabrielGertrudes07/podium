//go:build !privado

package main

import "io"

// comandoPrivado: na build pública não há subcomandos extras de "accounts".
func comandoPrivado([]string, io.Writer, io.Writer) (int, bool) { return 0, false }
