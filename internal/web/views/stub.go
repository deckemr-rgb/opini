package views

// STUB sementara agar paket lain bisa dikompilasi selama pembangunan paralel.
// Agen UI MENGHAPUS file ini dan menggantinya dengan file .templ bersignature sama persis.

import (
	"context"
	"fmt"
	"html"
	"io"

	"github.com/a-h/templ"
)

func stub(name string) templ.Component {
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		_, err := fmt.Fprintf(w, "<!doctype html><title>%s</title><p>%s</p>", html.EscapeString(name), html.EscapeString(name))
		return err
	})
}

func LoginPage(vm LoginVM) templ.Component                      { return stub("login") }
func Beranda(p PageVM) templ.Component                          { return stub("beranda") }
func PencarianForm(p PageVM, f SearchFormVM) templ.Component    { return stub("pencarian") }
func Placeholder(p PageVM) templ.Component                      { return stub(p.Title) }
func DevKomponen(p PageVM) templ.Component                      { return stub("dev komponen") }
func ErrorPage(p PageVM, code int, msg string) templ.Component  { return stub(msg) }
