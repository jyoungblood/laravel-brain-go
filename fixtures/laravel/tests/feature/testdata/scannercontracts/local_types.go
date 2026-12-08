package scannercontracts

import "go.laravel.com/httpclient"

var _ = httpclient.Get

type LocalTypeService struct{}

func (LocalTypeService) Work() string { return "package" }

type LocalTypeOther struct{}

func (LocalTypeOther) Work() string { return "other" }

func LocalTypeShadowsPackage() string {
	type LocalTypeService struct{ Work func() string }
	value := LocalTypeService{Work: func() string { return "local" }}
	return value.Work()
}
func LocalAliasUsesDeclaredType() string {
	type Alias = LocalTypeOther
	value := Alias{}
	return value.Work()
}
func LocalDefinedTypePromotesEmbeddedMethod() string {
	type Wrapper struct{ LocalTypeOther }
	return (Wrapper{}).Work()
}

func (LocalTypeOther) Get(_ string) string { return "other" }
func LocalAliasShadowsImport() string {
	type httpclient = LocalTypeOther
	return httpclient.Get(LocalTypeOther{}, "https://local.test")
}
func LocalAliasShadowsBuiltin() string {
	type string = LocalTypeOther
	return (string{}).Work()
}
