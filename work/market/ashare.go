package market

// AShareSource selects the provider for mainland stocks and indices only.
type AShareSource string

const (
	AShareAuto      AShareSource = ""
	AShareEastmoney AShareSource = "eastmoney"
	AShareTencent   AShareSource = "tencent"
	AShareTDX       AShareSource = "tdx"
)

func (s AShareSource) Normalized() AShareSource {
	switch s {
	case AShareEastmoney, AShareTencent, AShareTDX:
		return s
	}
	return AShareAuto
}

// Label returns a translation key for the source picker.
func (s AShareSource) Label() string {
	switch s.Normalized() {
	case AShareEastmoney:
		return "Eastmoney"
	case AShareTencent:
		return "Tencent Finance"
	case AShareTDX:
		return "TDX"
	}
	return "Auto"
}

func IsAShare(id string) bool {
	in, ok := InstrumentOf(id)
	return ok && IsEastmoney(id) && in.Loc == shanghai
}
