/*
MIT License

Copyright (c) 2023-2026 The Trzsz SSH Authors.

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
*/

package tssh

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseForwardCfgExpandsTokens(t *testing.T) {
	param := &sshParam{host: "target.example", port: "2222"}
	const config = "8000 %h:%p"
	rule, err := parseForwardCfg(param, config)
	require.NoError(t, err)
	require.Equal(t, config, rule.String())
	require.Equal(t, 8000, rule.BindPort)
	require.Equal(t, param.host, rule.DestHost)
	require.Equal(t, 2222, rule.DestPort)

	_, err = parseForwardCfg(param, "8000 %h:%x")
	require.ErrorContains(t, err, "expand forwarding config [8000 %h:%x] failed")
}
