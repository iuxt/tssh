package configfile

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestDecodeStrictDocument(t *testing.T) {
	var doc struct {
		Version int `yaml:"version"`
	}
	require.NoError(t, Decode([]byte("version: 1\n"), &doc))
	require.Equal(t, 1, doc.Version)
	for _, input := range []string{
		"version: PRIVATE_VALUE",
		"version: 1\nunknown: PRIVATE_VALUE",
		"version: 1\n---\nversion: 2",
		"version: &v 1",
		"version: null",
		"version: 1.5",
	} {
		err := Decode([]byte(input), &doc)
		require.Error(t, err, input)
		require.NotContains(t, err.Error(), "PRIVATE_VALUE")
	}
}

func TestEditHostsRetryPreservesCommentsAndLineEndings(t *testing.T) {
	original := []byte("version: 1\r\nhosts:\r\n  - name: old # keep\r\n")
	cancel := errors.New("cancel edit")
	_, err := EditHosts(original, func(hosts *yaml.Node) error {
		require.NoError(t, Set(hosts.Content[0], "name", "discarded"))
		return cancel
	})
	require.ErrorIs(t, err, cancel)

	updated, err := EditHosts(original, func(hosts *yaml.Node) error {
		host := hosts.Content[0]
		require.Equal(t, "old", Child(host, "name").Value)
		require.NoError(t, Set(host, "session.log", true))
		require.NoError(t, Set(host, "session.log", nil))
		require.Nil(t, Child(host, "session"))
		return Set(host, "name", "new")
	})
	require.NoError(t, err)
	require.Equal(t, "version: 1\r\nhosts:\r\n  - name: new # keep\r\n", string(updated))
}
