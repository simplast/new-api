package claude

import (
	"testing"

	"github.com/MoeForge/moego/ojson"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPatchClaudeMessageDeltaUsageDataPreserveUnknownFields(t *testing.T) {
	originalData := `{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":53},"vendor_meta":{"trace_id":"trace_001"}}`
	usage := &dto.ClaudeUsage{
		InputTokens:              100,
		CacheReadInputTokens:     30,
		CacheCreationInputTokens: 50,
	}

	patchedData := patchClaudeMessageDeltaUsageData(originalData, usage)

	require.Equal(t, "message_delta", ojson.Get(patchedData, "type").String())
	require.Equal(t, "end_turn", ojson.Get(patchedData, "delta.stop_reason").String())
	require.Equal(t, "trace_001", ojson.Get(patchedData, "vendor_meta.trace_id").String())
	require.EqualValues(t, 53, ojson.Get(patchedData, "usage.output_tokens").Int())
	require.EqualValues(t, 100, ojson.Get(patchedData, "usage.input_tokens").Int())
	require.EqualValues(t, 30, ojson.Get(patchedData, "usage.cache_read_input_tokens").Int())
	require.EqualValues(t, 50, ojson.Get(patchedData, "usage.cache_creation_input_tokens").Int())
}

func TestPatchClaudeMessageDeltaUsageDataZeroValueChecks(t *testing.T) {
	originalData := `{"type":"message_delta","usage":{"output_tokens":53,"input_tokens":9,"cache_read_input_tokens":0}}`
	usage := &dto.ClaudeUsage{
		InputTokens:              100,
		CacheReadInputTokens:     30,
		CacheCreationInputTokens: 0,
	}

	patchedData := patchClaudeMessageDeltaUsageData(originalData, usage)

	require.EqualValues(t, 9, ojson.Get(patchedData, "usage.input_tokens").Int())
	require.EqualValues(t, 30, ojson.Get(patchedData, "usage.cache_read_input_tokens").Int())
	assert.False(t, ojson.Get(patchedData, "usage.cache_creation_input_tokens").Exists())
}

func TestShouldSkipClaudeMessageDeltaUsagePatch(t *testing.T) {
	originGlobalPassThrough := model_setting.GetGlobalSettings().PassThroughRequestEnabled
	t.Cleanup(func() {
		model_setting.GetGlobalSettings().PassThroughRequestEnabled = originGlobalPassThrough
	})

	model_setting.GetGlobalSettings().PassThroughRequestEnabled = true
	assert.True(t, shouldSkipClaudeMessageDeltaUsagePatch(&relaycommon.RelayInfo{}))

	model_setting.GetGlobalSettings().PassThroughRequestEnabled = false
	assert.True(t, shouldSkipClaudeMessageDeltaUsagePatch(&relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{ChannelSetting: dto.ChannelSettings{PassThroughBodyEnabled: true}},
	}))
	assert.False(t, shouldSkipClaudeMessageDeltaUsagePatch(&relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{ChannelSetting: dto.ChannelSettings{PassThroughBodyEnabled: false}},
	}))
}

func TestBuildMessageDeltaPatchUsage(t *testing.T) {
	t.Run("merge missing fields from claudeInfo", func(t *testing.T) {
		claudeResponse := &dto.ClaudeResponse{Usage: &dto.ClaudeUsage{OutputTokens: 53}}
		claudeInfo := &ClaudeResponseInfo{
			Usage: &dto.Usage{
				PromptTokens: 100,
				PromptTokensDetails: dto.InputTokenDetails{
					CachedTokens:         30,
					CachedCreationTokens: 50,
				},
				ClaudeCacheCreation5mTokens: 10,
				ClaudeCacheCreation1hTokens: 20,
			},
		}

		usage := buildMessageDeltaPatchUsage(claudeResponse, claudeInfo)
		require.NotNil(t, usage)
		require.EqualValues(t, 100, usage.InputTokens)
		require.EqualValues(t, 30, usage.CacheReadInputTokens)
		require.EqualValues(t, 50, usage.CacheCreationInputTokens)
		require.EqualValues(t, 53, usage.OutputTokens)
		require.NotNil(t, usage.CacheCreation)
		require.EqualValues(t, 30, usage.CacheCreation.Ephemeral5mInputTokens)
		require.EqualValues(t, 20, usage.CacheCreation.Ephemeral1hInputTokens)
	})

	t.Run("keep upstream non-zero values", func(t *testing.T) {
		claudeResponse := &dto.ClaudeResponse{Usage: &dto.ClaudeUsage{
			InputTokens:              9,
			CacheReadInputTokens:     7,
			CacheCreationInputTokens: 6,
		}}
		claudeInfo := &ClaudeResponseInfo{Usage: &dto.Usage{
			PromptTokens: 100,
			PromptTokensDetails: dto.InputTokenDetails{
				CachedTokens:         30,
				CachedCreationTokens: 50,
			},
		}}

		usage := buildMessageDeltaPatchUsage(claudeResponse, claudeInfo)
		require.EqualValues(t, 9, usage.InputTokens)
		require.EqualValues(t, 7, usage.CacheReadInputTokens)
		require.EqualValues(t, 6, usage.CacheCreationInputTokens)
	})

	t.Run("omit cache creation when no frame reports a split", func(t *testing.T) {
		claudeResponse := &dto.ClaudeResponse{Usage: &dto.ClaudeUsage{
			OutputTokens:             53,
			CacheCreationInputTokens: 50,
		}}
		claudeInfo := &ClaudeResponseInfo{Usage: &dto.Usage{
			PromptTokensDetails: dto.InputTokenDetails{
				CachedCreationTokens: 50,
			},
		}}

		usage := buildMessageDeltaPatchUsage(claudeResponse, claudeInfo)
		require.NotNil(t, usage)
		require.Nil(t, usage.CacheCreation)
	})
}

// message_start without a cache_creation split leaves the tier unknown, so the
// message_delta patch must not invent an all-5m one.
func TestMessageDeltaPatchOmitsSynthesizedCacheCreationSplit(t *testing.T) {
	info := &ClaudeResponseInfo{Usage: &dto.Usage{}}
	FormatClaudeResponseInfo(&dto.ClaudeResponse{
		Type: "message_start",
		Message: &dto.ClaudeMediaMessage{Id: "msg_1", Model: "claude-sonnet-5", Usage: &dto.ClaudeUsage{
			InputTokens:              12,
			CacheCreationInputTokens: 17383,
			OutputTokens:             1,
		}},
	}, nil, info)
	delta := &dto.ClaudeResponse{Type: "message_delta", Usage: &dto.ClaudeUsage{
		InputTokens:              12,
		CacheCreationInputTokens: 17383,
		OutputTokens:             5,
	}}
	FormatClaudeResponseInfo(delta, nil, info)

	patched := buildMessageDeltaPatchUsage(delta, info)
	require.NotNil(t, patched)
	require.EqualValues(t, 17383, patched.CacheCreationInputTokens)
	require.Nil(t, patched.CacheCreation)
}

// message_delta reports a cumulative split; the 1h tier from message_start must
// survive and 5m has to take the rest of the total, never more than it.
func TestMessageDeltaCacheCreationSplitNotDoubleCounted(t *testing.T) {
	info := &ClaudeResponseInfo{Usage: &dto.Usage{}}
	FormatClaudeResponseInfo(&dto.ClaudeResponse{
		Type: "message_start",
		Message: &dto.ClaudeMediaMessage{Id: "msg_1", Model: "claude-sonnet-5", Usage: &dto.ClaudeUsage{
			InputTokens:              12,
			CacheCreationInputTokens: 17383,
			OutputTokens:             1,
			CacheCreation: &dto.ClaudeCacheCreationUsage{
				Ephemeral5mInputTokens: 8691,
				Ephemeral1hInputTokens: 8692,
			},
		}},
	}, nil, info)
	delta := &dto.ClaudeResponse{Type: "message_delta", Usage: &dto.ClaudeUsage{
		InputTokens:              12,
		CacheCreationInputTokens: 17383,
		OutputTokens:             5,
		CacheCreation: &dto.ClaudeCacheCreationUsage{
			Ephemeral5mInputTokens: 17383,
		},
	}}
	FormatClaudeResponseInfo(delta, nil, info)

	u := info.Usage
	require.Equal(t, 8691, u.ClaudeCacheCreation5mTokens)
	require.Equal(t, 8692, u.ClaudeCacheCreation1hTokens)
	require.LessOrEqual(t, u.ClaudeCacheCreation5mTokens+u.ClaudeCacheCreation1hTokens, u.PromptTokensDetails.CachedCreationTokens)

	patched := buildMessageDeltaPatchUsage(delta, info)
	require.NotNil(t, patched.CacheCreation)
	require.EqualValues(t, 8691, patched.CacheCreation.Ephemeral5mInputTokens)
	require.EqualValues(t, 8692, patched.CacheCreation.Ephemeral1hInputTokens)
}

// Cache creation that grows during the turn (server-tool writes) lands on 5m,
// while the 1h tier keeps the first frame's count.
func TestMessageDeltaCacheCreationGrowthGoesTo5m(t *testing.T) {
	info := &ClaudeResponseInfo{Usage: &dto.Usage{}}
	FormatClaudeResponseInfo(&dto.ClaudeResponse{
		Type: "message_start",
		Message: &dto.ClaudeMediaMessage{Id: "msg_1", Model: "claude-sonnet-5", Usage: &dto.ClaudeUsage{
			InputTokens:              12,
			CacheCreationInputTokens: 1000,
			CacheCreation:            &dto.ClaudeCacheCreationUsage{Ephemeral5mInputTokens: 400, Ephemeral1hInputTokens: 600},
		}},
	}, nil, info)
	FormatClaudeResponseInfo(&dto.ClaudeResponse{
		Type: "message_delta",
		Usage: &dto.ClaudeUsage{
			InputTokens:              12,
			CacheCreationInputTokens: 1500,
			CacheCreation:            &dto.ClaudeCacheCreationUsage{Ephemeral5mInputTokens: 1500},
		},
	}, nil, info)

	require.Equal(t, 900, info.Usage.ClaudeCacheCreation5mTokens)
	require.Equal(t, 600, info.Usage.ClaudeCacheCreation1hTokens)
}
