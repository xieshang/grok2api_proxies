package sbox

import "github.com/sagernet/sing-box/option"

// BuildSingleNodeOutbound converts a proxy URI into a sing-box outbound.
func BuildSingleNodeOutbound(tag, uri string, skipCertVerify bool) (option.Outbound, error) {
	return buildNodeOutbound(tag, uri, skipCertVerify)
}
