package ui

import (
	"strings"

	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

// go-musicfox 应用级 MessageID。
const (
	MsgSearchPageTitle       model.MessageID = "search.page.title"
	MsgSearchPlaceholder     model.MessageID = "search.placeholder"
	MsgSearchKeywordRequired model.MessageID = "search.keyword_required"
	MsgSearchUnknownError    model.MessageID = "search.unknown_error"
	MsgSearchNetworkError    model.MessageID = "search.network_error"

	MsgLoginPageTitle           model.MessageID = "login.page.title"
	MsgLoginPageSubtitle        model.MessageID = "login.page.subtitle"
	MsgLoginAccountPlaceholder  model.MessageID = "login.account.placeholder"
	MsgLoginPasswordPlaceholder model.MessageID = "login.password.placeholder"
	MsgLoginCookiePlaceholder   model.MessageID = "login.cookie.placeholder"
	MsgLoginAccountTab          model.MessageID = "login.tab.account"
	MsgLoginCookieTab           model.MessageID = "login.tab.cookie"
	MsgLoginQRCodeButton        model.MessageID = "login.button.qrcode"
	MsgLoginQRCodeContinue      model.MessageID = "login.button.qrcode_continue"
	MsgLoginCredentialRequired  model.MessageID = "login.error.credential_required"
	MsgLoginFailed              model.MessageID = "login.error.failed"
	MsgLoginUnknownError        model.MessageID = "login.error.unknown"
	MsgLoginNetworkError        model.MessageID = "login.error.network"
	MsgLoginTooManyRequests     model.MessageID = "login.error.too_many_requests"
	MsgLoginInvalidCredentials  model.MessageID = "login.error.invalid_credentials"
	MsgLoginVersionTooOld       model.MessageID = "login.error.version_too_old"
	MsgLogin2FANotSupported     model.MessageID = "login.error.2fa_not_supported"
	MsgLoginCookieInvalid       model.MessageID = "login.error.cookie_invalid"
	MsgLoginCookieVerifying     model.MessageID = "login.cookie.verifying"
	MsgLoginCookieRequired      model.MessageID = "login.error.cookie_required"

	MsgLoginWebviewButton      model.MessageID = "login.button.webview"
	MsgLoginWebviewPageTitle   model.MessageID = "login.webview.page.title"
	MsgLoginWebviewWaiting     model.MessageID = "login.webview.waiting"
	MsgLoginWebviewVerifying   model.MessageID = "login.webview.verifying"
	MsgLoginWebviewSuccess     model.MessageID = "login.webview.success"
	MsgLoginWebviewCancelled   model.MessageID = "login.webview.cancelled"
	MsgLoginWebviewFailed      model.MessageID = "login.webview.failed"
	MsgLoginWebviewUnsupported model.MessageID = "login.webview.unsupported"
	MsgLoginWebviewUnavailable model.MessageID = "login.webview.unavailable"

	MsgQRLoginPageTitle       model.MessageID = "qr_login.page.title"
	MsgQRLoginGenerating      model.MessageID = "qr_login.generating"
	MsgQRLoginShortWindow     model.MessageID = "qr_login.short_window"
	MsgQRLoginResize          model.MessageID = "qr_login.resize"
	MsgQRLoginScanPrompt      model.MessageID = "qr_login.scan_prompt"
	MsgQRLoginSuccess         model.MessageID = "qr_login.success"
	MsgQRLoginExpired         model.MessageID = "qr_login.expired"
	MsgQRLoginExpiredAction   model.MessageID = "qr_login.expired_action"
	MsgQRLoginWaitingScan     model.MessageID = "qr_login.waiting_scan"
	MsgQRLoginWaitingConfirm  model.MessageID = "qr_login.waiting_confirm"
	MsgQRLoginUnknownStatus   model.MessageID = "qr_login.unknown_status"
	MsgQRLoginError           model.MessageID = "qr_login.error"
	MsgQRLoginOpenImageFailed model.MessageID = "qr_login.open_image_failed"
	MsgQRLoginGetCodeFailed   model.MessageID = "qr_login.get_code_failed"

	MsgOperationFailed           model.MessageID = "operation.failed"
	MsgOperationLogoutSuccess    model.MessageID = "operation.logout.success"
	MsgOperationLogoutCleared    model.MessageID = "operation.logout.cleared"
	MsgOperationLikeFailed       model.MessageID = "operation.like.failed"
	MsgOperationLikeAdded        model.MessageID = "operation.like.added"
	MsgOperationLikeRemoved      model.MessageID = "operation.like.removed"
	MsgOperationFMDisliked       model.MessageID = "operation.fm.disliked"
	MsgOperationDownloading      model.MessageID = "operation.download.downloading"
	MsgOperationDownloadSuccess  model.MessageID = "operation.download.success"
	MsgOperationDownloadExists   model.MessageID = "operation.download.exists"
	MsgOperationDownloadFailed   model.MessageID = "operation.download.failed"
	MsgOperationShareSuccess     model.MessageID = "operation.share.success"
	MsgOperationShareFailed      model.MessageID = "operation.share.failed"
	MsgOperationCacheCleared     model.MessageID = "operation.cache.cleared"
	MsgOperationCacheClearFailed model.MessageID = "operation.cache.clear_failed"

	MsgIntelligenceEmpty  model.MessageID = "intelligence.empty"
	MsgIntelligenceFailed model.MessageID = "intelligence.failed"

	MsgMenuCurrentPlaylist    model.MessageID = "menu.current_playlist"
	MsgMenuSimilarSongs       model.MessageID = "menu.similar_songs"
	MsgMenuMyPlaylists        model.MessageID = "menu.my_playlists"
	MsgMenuSearchResult       model.MessageID = "menu.search_result"
	MsgMenuOperationTarget    model.MessageID = "menu.operation.target"
	MsgMenuOperationNoPlaying model.MessageID = "menu.operation.no_playing"
	MsgMenuOperationUnknown   model.MessageID = "menu.operation.unknown"

	MsgErrorNoAlbum     model.MessageID = "error.no_album"
	MsgErrorNoArtist    model.MessageID = "error.no_artist"
	MsgPromptConfirm    model.MessageID = "prompt.confirm"
	MsgPromptClearCache model.MessageID = "prompt.clear_cache"

	MsgCommentOpenSong         model.MessageID = "comment.open.song"
	MsgCommentOpenAlbum        model.MessageID = "comment.open.album"
	MsgCommentOpenPlaylist     model.MessageID = "comment.open.playlist"
	MsgCommentPostNew          model.MessageID = "comment.post_new"
	MsgCommentViewReplies      model.MessageID = "comment.view_replies"
	MsgCommentViewMoreReplies  model.MessageID = "comment.view_more_replies"
	MsgCommentCollapseReplies  model.MessageID = "comment.collapse_replies"
	MsgCommentEmpty            model.MessageID = "comment.empty"
	MsgCommentLoadFailed       model.MessageID = "comment.load_failed"
	MsgCommentPageTitle        model.MessageID = "comment.page.title"
	MsgCommentReplyPageTitle   model.MessageID = "comment.page.reply_title"
	MsgCommentInputPlaceholder model.MessageID = "comment.input.placeholder"
	MsgCommentContentRequired  model.MessageID = "comment.error.required"
	MsgCommentContentTooLong   model.MessageID = "comment.error.too_long"
	MsgCommentPostSuccess      model.MessageID = "comment.post.success"
	MsgCommentReplySuccess     model.MessageID = "comment.reply.success"
	MsgCommentLikeFailed       model.MessageID = "comment.like.failed"
	MsgCommentDeleteSuccess    model.MessageID = "comment.delete.success"
	MsgCommentDeleteFailed     model.MessageID = "comment.delete.failed"
	MsgCommentDeleteTitle      model.MessageID = "comment.delete.title"
	MsgCommentDeleteConfirm    model.MessageID = "comment.delete.confirm"
	MsgCommentCopySuccess      model.MessageID = "comment.copy.success"
	MsgCommentCopyFailed       model.MessageID = "comment.copy.failed"
	MsgCommentNeedLogin        model.MessageID = "comment.error.need_login"
	MsgPlaybackLikeNeedLogin   model.MessageID = "playback.like.need_login"
	MsgCommentTooManyRequests  model.MessageID = "comment.error.too_many_requests"
	MsgCommentNetworkError     model.MessageID = "comment.error.network"
	MsgCommentOperationFailed  model.MessageID = "comment.error.operation_failed"
	MsgCommentLike             model.MessageID = "comment.action.like"
	MsgCommentUnlike           model.MessageID = "comment.action.unlike"
	MsgCommentReply            model.MessageID = "comment.action.reply"
	MsgCommentCopy             model.MessageID = "comment.action.copy"
	MsgCommentDelete           model.MessageID = "comment.action.delete"
	MsgCommentSortRecommend    model.MessageID = "comment.sort.recommend"
	MsgCommentSortHot          model.MessageID = "comment.sort.hot"
	MsgCommentSortNewest       model.MessageID = "comment.sort.newest"
	MsgCommentRefresh          model.MessageID = "comment.action.refresh"
	MsgCommentUnknownUser      model.MessageID = "comment.unknown_user"

	MsgCommentDetailTitle  model.MessageID = "comment.detail.title"
	MsgCommentDetailEmpty  model.MessageID = "comment.detail.empty"
	MsgCommentActionDetail model.MessageID = "comment.detail.action"
	MsgCommentListTitle    model.MessageID = "comment.list.title"
	MsgCommentSortSummary  model.MessageID = "comment.sort.summary"
	MsgCommentTotal        model.MessageID = "comment.total"
	MsgCommentListHint     model.MessageID = "comment.list.hint"
	MsgCommentActionsTitle model.MessageID = "comment.actions.title"
	MsgCommentPreviewMore  model.MessageID = "comment.preview.more"

	MsgStyleAll                 model.MessageID = "style.all"
	MsgStyleSongs               model.MessageID = "style.songs"
	MsgStylePlaylists           model.MessageID = "style.playlists"
	MsgStyleArtists             model.MessageID = "style.artists"
	MsgStyleEmpty               model.MessageID = "style.empty"
	MsgStyleLoadFailed          model.MessageID = "style.load_failed"
	MsgStyleDailyEmpty          model.MessageID = "style.daily.empty"
	MsgStylePreference          model.MessageID = "style.preference"
	MsgStylePreferenceSave      model.MessageID = "style.preference.save"
	MsgStylePreferenceSaved     model.MessageID = "style.preference.saved"
	MsgStylePreferenceFailed    model.MessageID = "style.preference.failed"
	MsgStylePreferenceNeedLogin model.MessageID = "style.preference.need_login"
	MsgStyleRecommendHint       model.MessageID = "style.recommend.hint"
	MsgStylePreferenceHint      model.MessageID = "style.preference.hint"

	MsgRankEmpty      model.MessageID = "rank.empty"
	MsgRankLoadFailed model.MessageID = "rank.load_failed"

	MsgSymbolCheckTitle      model.MessageID = "symbol.check.title"
	MsgSymbolCheckStart      model.MessageID = "symbol.check.start"
	MsgSymbolCheckIntro      model.MessageID = "symbol.check.intro"
	MsgSymbolCheckPreset     model.MessageID = "symbol.check.preset"
	MsgSymbolCheckUse        model.MessageID = "symbol.check.use"
	MsgSymbolCheckClose      model.MessageID = "symbol.check.close"
	MsgSymbolCheckSaved      model.MessageID = "symbol.check.saved"
	MsgSymbolCheckSaveFailed model.MessageID = "symbol.check.save_failed"
	MsgSymbolCheckSummary    model.MessageID = "symbol.check.summary"
	MsgSymbolCheckHidden     model.MessageID = "symbol.check.hidden"
	MsgSymbolCheckSpace      model.MessageID = "symbol.check.space"
	MsgSymbolCheckGuide      model.MessageID = "symbol.check.guide"
	MsgSymbolCheckSample     model.MessageID = "symbol.check.sample"
	MsgSymbolCheckColumn     model.MessageID = "symbol.check.column"
	MsgSymbolCheckCustom     model.MessageID = "symbol.check.custom"
	MsgSymbolCheckDefault    model.MessageID = "symbol.check.default"
	MsgSymbolCheckEntryHint  model.MessageID = "symbol.check.entry_hint"

	MsgBroadcastLoadFailed      model.MessageID = "broadcast.load_failed"
	MsgBroadcastEmpty           model.MessageID = "broadcast.empty"
	MsgBroadcastLive            model.MessageID = "broadcast.live"
	MsgBroadcastLiveUnavailable model.MessageID = "broadcast.live.unavailable"
	MsgBroadcastLiveUnsupported model.MessageID = "broadcast.live.unsupported"
	MsgBroadcastLiveExpired     model.MessageID = "broadcast.live.expired"
	MsgBroadcastSubscribe       model.MessageID = "broadcast.subscribe"
	MsgBroadcastUnsubscribe     model.MessageID = "broadcast.unsubscribe"
	MsgBroadcastSubscribed      model.MessageID = "broadcast.subscribed"
	MsgBroadcastNotSubscribed   model.MessageID = "broadcast.not_subscribed"
	MsgBroadcastSubSuccess      model.MessageID = "broadcast.sub.success"
	MsgBroadcastUnsubSuccess    model.MessageID = "broadcast.unsub.success"
	MsgBroadcastSubFailed       model.MessageID = "broadcast.sub.failed"
	MsgBroadcastNeedLogin       model.MessageID = "broadcast.need_login"
	MsgDifmLoadFailed           model.MessageID = "difm.load_failed"
	MsgDifmEmpty                model.MessageID = "difm.empty"
	MsgVoicelistSearchFailed    model.MessageID = "voicelist.search_failed"
	MsgVoicelistEmpty           model.MessageID = "voicelist.empty"
	MsgPodcastLoadFailed        model.MessageID = "podcast.load_failed"
	MsgPodcastEmpty             model.MessageID = "podcast.empty"

	MsgRSSMenuTitle         model.MessageID = "rss.menu.title"
	MsgRSSAdd               model.MessageID = "rss.add"
	MsgRSSAddPageTitle      model.MessageID = "rss.add.page.title"
	MsgRSSAddPlaceholder    model.MessageID = "rss.add.placeholder"
	MsgRSSURLRequired       model.MessageID = "rss.url.required"
	MsgRSSAddSuccess        model.MessageID = "rss.add.success"
	MsgRSSAddFailed         model.MessageID = "rss.add.failed"
	MsgRSSLoading           model.MessageID = "rss.loading"
	MsgRSSLoadFailed        model.MessageID = "rss.load.failed"
	MsgRSSEmpty             model.MessageID = "rss.empty"
	MsgRSSRefreshSuccess    model.MessageID = "rss.refresh.success"
	MsgRSSRefreshing        model.MessageID = "rss.refreshing"
	MsgRSSDeleteSuccess     model.MessageID = "rss.delete.success"
	MsgRSSRefreshAction     model.MessageID = "rss.refresh.action"
	MsgRSSDeleteAction      model.MessageID = "rss.delete.action"
	MsgRSSUnsupportedTitle  model.MessageID = "rss.unsupported.title"
	MsgRSSUnsupportedFormat model.MessageID = "rss.unsupported.format"
	MsgRSSUnsupportedTag    model.MessageID = "rss.unsupported.tag"
	MsgRSSEpisodeCount      model.MessageID = "rss.episode.count"
	MsgRSSTranscriptTitle   model.MessageID = "rss.transcript.title"
	MsgRSSChaptersTitle     model.MessageID = "rss.chapters.title"
	MsgRSSContentLoading    model.MessageID = "rss.content.loading"
	MsgRSSContentFailed     model.MessageID = "rss.content.failed"
	MsgRSSContentEmpty      model.MessageID = "rss.content.empty"

	MsgLyricMarkTitle       model.MessageID = "lyric.mark.title"
	MsgLyricMarkSuccess     model.MessageID = "lyric.mark.success"
	MsgLyricMarkFailed      model.MessageID = "lyric.mark.failed"
	MsgLyricMarkNoLyric     model.MessageID = "lyric.mark.no_lyric"
	MsgLyricMarkNeedLogin   model.MessageID = "lyric.mark.need_login"
	MsgLyricMarkUnsupported model.MessageID = "lyric.mark.unsupported"

	MsgTogetherTitle            model.MessageID = "together.title"
	MsgTogetherMatchDouble      model.MessageID = "together.match.double"
	MsgTogetherMatchMulti       model.MessageID = "together.match.multi"
	MsgTogetherMatchSong        model.MessageID = "together.match.song"
	MsgTogetherMatchWaiting     model.MessageID = "together.match.waiting"
	MsgTogetherMatchCancel      model.MessageID = "together.match.cancel"
	MsgTogetherMatchNoSong      model.MessageID = "together.match.no_song"
	MsgTogetherMatchTimeout     model.MessageID = "together.match.timeout"
	MsgTogetherCreate           model.MessageID = "together.create"
	MsgTogetherJoin             model.MessageID = "together.join"
	MsgTogetherLeave            model.MessageID = "together.leave"
	MsgTogetherCreateOK         model.MessageID = "together.create.success"
	MsgTogetherCreateFailed     model.MessageID = "together.create.failed"
	MsgTogetherJoinOK           model.MessageID = "together.join.success"
	MsgTogetherJoinFailed       model.MessageID = "together.join.failed"
	MsgTogetherLeaveOK          model.MessageID = "together.leave.success"
	MsgTogetherLeaveFailed      model.MessageID = "together.leave.failed"
	MsgTogetherNeedLogin        model.MessageID = "together.need_login"
	MsgTogetherRoom             model.MessageID = "together.room"
	MsgTogetherHistory          model.MessageID = "together.history"
	MsgTogetherHistoryEmpty     model.MessageID = "together.history.empty"
	MsgTogetherHistoryFailed    model.MessageID = "together.history.failed"
	MsgTogetherHistoryLimited   model.MessageID = "together.history.limited"
	MsgTogetherMembers          model.MessageID = "together.members"
	MsgTogetherNoRoom           model.MessageID = "together.no_room"
	MsgTogetherJoinPage         model.MessageID = "together.join.page"
	MsgTogetherJoinHint         model.MessageID = "together.join.hint"
	MsgTogetherInvalidInput     model.MessageID = "together.invalid_input"
	MsgTogetherCopyLink         model.MessageID = "together.copy_link"
	MsgTogetherCopyOK           model.MessageID = "together.copy.success"
	MsgTogetherCopyFailed       model.MessageID = "together.copy.failed"
	MsgTogetherCreateDouble     model.MessageID = "together.create.double"
	MsgTogetherCreateMulti      model.MessageID = "together.create.multi"
	MsgTogetherJoinClipboard    model.MessageID = "together.join.clipboard"
	MsgTogetherClipboardEmpty   model.MessageID = "together.clipboard.empty"
	MsgTogetherCurrentSong      model.MessageID = "together.current_song"
	MsgTogetherRefresh          model.MessageID = "together.refresh"
	MsgTogetherKindDouble       model.MessageID = "together.kind.double"
	MsgTogetherKindMulti        model.MessageID = "together.kind.multi"
	MsgTogetherOnline           model.MessageID = "together.online"
	MsgTogetherRoomUnavailable  model.MessageID = "together.room.unavailable"
	MsgTogetherPlaybackLocked   model.MessageID = "together.playback.locked"
	MsgTogetherPlaybackReadOnly model.MessageID = "together.playback.read_only"
	MsgTogetherSkip             model.MessageID = "together.skip"
	MsgTogetherSkipOK           model.MessageID = "together.skip.success"
	MsgTogetherSkipFailed       model.MessageID = "together.skip.failed"
	MsgTogetherRecommend        model.MessageID = "together.recommend"
	MsgTogetherRecommendOK      model.MessageID = "together.recommend.success"
	MsgTogetherRecommendFailed  model.MessageID = "together.recommend.failed"
)

// zhMessages 覆盖 foxful-cli 内置组件（帮助提示、表格、文件选择器、表单、弹窗等）
// 使用的可翻译文案，使其与 go-musicfox 的中文界面保持一致。
var zhMessages = map[model.MessageID]string{
	model.MsgHintNavigate:   "导航",
	model.MsgHintConfirm:    "确认",
	model.MsgHintBack:       "返回",
	model.MsgHintQuit:       "退出",
	model.MsgHintSearch:     "搜索",
	model.MsgNoData:         "暂无数据",
	model.MsgNoColumns:      "暂无列",
	model.MsgEmptyDirectory: "(空目录)",
	model.MsgReadError:      "错误: %s",
	model.MsgYes:            "是",
	model.MsgNo:             "否",
	model.MsgConfirm:        "确认",
	model.MsgCancel:         "取消",
	model.MsgFieldRequired:  "此项为必填",

	MsgSearchPageTitle:       "搜索",
	MsgSearchPlaceholder:     " 输入关键词",
	MsgSearchKeywordRequired: "关键词不得为空",
	MsgSearchUnknownError:    "未知错误，请稍后再试~",
	MsgSearchNetworkError:    "网络异常，请稍后再试~",

	MsgLoginPageTitle:           "用户登录",
	MsgLoginPageSubtitle:        "手机号或邮箱",
	MsgLoginAccountPlaceholder:  "手机号或邮箱",
	MsgLoginPasswordPlaceholder: "密码",
	MsgLoginCookiePlaceholder:   "请输入 Cookie",
	MsgLoginAccountTab:          "手机号/邮箱登录",
	MsgLoginCookieTab:           "Cookie 登录",
	MsgLoginQRCodeButton:        "扫码登录",
	MsgLoginQRCodeContinue:      "已扫码登录，继续",
	MsgLoginCredentialRequired:  "请输入账号或密码",
	MsgLoginFailed:              "使用账号密码登录失败：",
	MsgLoginUnknownError:        "未知错误，请稍后再试！code: %d",
	MsgLoginNetworkError:        "网络异常，请检查后重试",
	MsgLoginTooManyRequests:     "请求过于频繁，请稍后再试~",
	MsgLoginInvalidCredentials:  "账号或密码错误，请重试",
	MsgLoginVersionTooOld:       "客户端版本过低，请升级到最新版本后重试",
	MsgLogin2FANotSupported:     "账号需要二阶段验证，目前暂不支持该功能",
	MsgLoginCookieInvalid:       "Cookie 格式错误: %w",
	MsgLoginCookieRequired:      "请输入 Cookie",

	MsgLoginWebviewButton:      "网页登录",
	MsgLoginWebviewPageTitle:   "网页登录",
	MsgLoginWebviewSuccess:     "登录成功！",
	MsgLoginWebviewCancelled:   "登录已取消",
	MsgLoginWebviewFailed:      "网页登录失败: ",
	MsgLoginWebviewUnsupported: "当前平台不支持网页登录",
	MsgLoginWebviewUnavailable: "网页登录不可用: ",

	MsgQRLoginPageTitle:       "二维码登录",
	MsgQRLoginShortWindow:     "窗口高度不足，按 'v' 查看二维码或增大窗口",
	MsgQRLoginResize:          "请增大终端窗口以显示二维码",
	MsgQRLoginScanPrompt:      "请使用网易云音乐APP扫码",
	MsgQRLoginSuccess:         "登录成功！",
	MsgQRLoginExpired:         "二维码已失效",
	MsgQRLoginExpiredAction:   "二维码已失效，请按 'b' 或 'esc' 返回",
	MsgQRLoginWaitingConfirm:  "已扫码，请在手机上确认登录",
	MsgQRLoginUnknownStatus:   "未知状态: %d，请返回重试",
	MsgQRLoginError:           "发生错误: ",
	MsgQRLoginOpenImageFailed: "打开二维码失败: ",
	MsgQRLoginGetCodeFailed:   "无法获取二维码, code: %.0f",

	MsgOperationFailed:           "操作失败",
	MsgOperationLogoutSuccess:    "登出成功",
	MsgOperationLogoutCleared:    "已清理用户信息",
	MsgOperationLikeFailed:       "加入或移出歌单失败",
	MsgOperationLikeAdded:        "已添加到我喜欢的歌曲",
	MsgOperationLikeRemoved:      "已从我喜欢的歌曲移除",
	MsgOperationFMDisliked:       "已标记为不喜欢",
	MsgOperationDownloadSuccess:  "下载完成",
	MsgOperationDownloadExists:   "文件已存在",
	MsgOperationDownloadFailed:   "下载失败",
	MsgOperationShareSuccess:     "已复制到剪贴板",
	MsgOperationShareFailed:      "分享失败",
	MsgOperationCacheCleared:     "缓存已清除",
	MsgOperationCacheClearFailed: "清除缓存失败",

	MsgIntelligenceEmpty:  "我喜欢的音乐为空，请先收藏歌曲再开启心动模式",
	MsgIntelligenceFailed: "开启心动模式失败，请稍后重试",

	MsgMenuCurrentPlaylist:    "当前播放列表",
	MsgMenuSimilarSongs:       "相似歌曲",
	MsgMenuMyPlaylists:        "我的歌单",
	MsgMenuSearchResult:       "搜索结果",
	MsgMenuOperationTarget:    "操作：",
	MsgMenuOperationNoPlaying: "当前无播放",
	MsgMenuOperationUnknown:   "未知操作对象",

	MsgErrorNoAlbum:     "歌曲没有专辑信息",
	MsgErrorNoArtist:    "歌曲没有歌手信息",
	MsgPromptConfirm:    "确定",
	MsgPromptClearCache: "清除缓存",

	MsgCommentOpenSong:        "查看评论",
	MsgCommentOpenAlbum:       "查看专辑评论",
	MsgCommentOpenPlaylist:    "查看歌单评论",
	MsgCommentPostNew:         "发表评论",
	MsgCommentViewReplies:     "查看 %d 条回复",
	MsgCommentViewMoreReplies: "查看更多回复",
	MsgCommentCollapseReplies: "收起回复",
	MsgCommentEmpty:           "暂无评论",
	MsgCommentLoadFailed:      "评论加载失败",
	MsgCommentPageTitle:       "评论：%s",
	MsgCommentReplyPageTitle:  "回复 @%s",
	MsgCommentContentRequired: "评论内容不能为空",
	MsgCommentContentTooLong:  "评论不能超过 140 字",
	MsgCommentPostSuccess:     "评论已发表",
	MsgCommentReplySuccess:    "回复已发送",
	MsgCommentLikeFailed:      "点赞失败",
	MsgCommentDeleteSuccess:   "评论已删除",
	MsgCommentDeleteFailed:    "删除评论失败",
	MsgCommentDeleteTitle:     "删除评论",
	MsgCommentDeleteConfirm:   "确定删除这条评论吗？",
	MsgCommentCopySuccess:     "评论已复制",
	MsgCommentCopyFailed:      "复制评论失败",
	MsgCommentNeedLogin:       "请先登录后再操作",
	MsgPlaybackLikeNeedLogin:  "请先登录后再收藏歌曲",
	MsgCommentTooManyRequests: "操作过于频繁，请稍后再试",
	MsgCommentNetworkError:    "网络异常，请稍后再试",
	MsgCommentOperationFailed: "操作失败",
	MsgCommentLike:            "点赞",
	MsgCommentUnlike:          "取消点赞",
	MsgCommentReply:           "回复",
	MsgCommentCopy:            "复制内容",
	MsgCommentDelete:          "删除",
	MsgCommentSortRecommend:   "推荐",
	MsgCommentSortHot:         "最热",
	MsgCommentSortNewest:      "最新",
	MsgCommentRefresh:         "刷新评论",
	MsgCommentUnknownUser:     "未知用户",

	MsgCommentDetailTitle:  "评论详情",
	MsgCommentDetailEmpty:  "（无内容）",
	MsgCommentActionDetail: "查看详情",
	MsgCommentListTitle:    "评论",
	MsgCommentSortSummary:  "排序：%s",
	MsgCommentTotal:        "共 %d 条",
	MsgCommentActionsTitle: "评论操作",

	MsgStyleAll:                 "全部（%s）",
	MsgStyleSongs:               "歌曲",
	MsgStylePlaylists:           "歌单",
	MsgStyleArtists:             "歌手",
	MsgStyleEmpty:               "该曲风暂无内容",
	MsgStyleLoadFailed:          "曲风加载失败",
	MsgStyleDailyEmpty:          "暂无风格推荐，请稍后再试",
	MsgStylePreference:          "设置曲风偏好",
	MsgStylePreferenceSave:      "使用当前分类",
	MsgStylePreferenceSaved:     "曲风偏好已保存",
	MsgStylePreferenceFailed:    "曲风偏好保存失败",
	MsgStylePreferenceNeedLogin: "请先登录后再设置曲风偏好",
	MsgStyleRecommendHint:       "右键设置曲风",

	MsgRankEmpty:      "暂无榜单内容",
	MsgRankLoadFailed: "榜单加载失败，请重试",

	MsgSymbolCheckTitle:      "Symbol 自检",
	MsgSymbolCheckStart:      "进行自检",
	MsgSymbolCheckIntro:      "请目视检查方框、缺字和错位；程序无法检测终端字体覆盖。",
	MsgSymbolCheckPreset:     "当前字符集：%s",
	MsgSymbolCheckUse:        "使用 %s",
	MsgSymbolCheckClose:      "关闭",
	MsgSymbolCheckSaved:      "已应用并保存 %s",
	MsgSymbolCheckSaveFailed: "符号预设保存失败",
	MsgSymbolCheckSummary:    "约束校验：%d 项通过 / %d 项异常；%d 项主题覆写",
	MsgSymbolCheckHidden:     "隐藏",
	MsgSymbolCheckSpace:      "空白",
	MsgSymbolCheckGuide:      "图标异常可试 unicode；仍错位可试 ascii。下方按钮切换并保存，关闭不会修改字符集。",
	MsgSymbolCheckSample:     "播放与网格参考（竖线应上下对齐）",
	MsgSymbolCheckColumn:     "| 配置键 | 符号 | 列宽 | 来源 |",
	MsgSymbolCheckCustom:     "主题覆写",
	MsgSymbolCheckDefault:    "内置",
	MsgSymbolCheckEntryHint:  "右键菜单底部可打开完整自检",

	MsgBroadcastLoadFailed:      "广播加载失败",
	MsgBroadcastEmpty:           "暂无广播",
	MsgBroadcastLive:            "正在直播：%s",
	MsgBroadcastLiveUnavailable: "该频道暂无直播流",
	MsgBroadcastLiveUnsupported: "当前播放引擎不支持直播流，请切换到 mpv",
	MsgBroadcastLiveExpired:     "直播流已失效，请重新选择频道",
	MsgBroadcastSubscribe:       "订阅",
	MsgBroadcastUnsubscribe:     "取消订阅",
	MsgBroadcastSubscribed:      "已订阅",
	MsgBroadcastNotSubscribed:   "未订阅",
	MsgBroadcastSubSuccess:      "订阅成功",
	MsgBroadcastUnsubSuccess:    "已取消订阅",
	MsgBroadcastSubFailed:       "订阅操作失败",
	MsgBroadcastNeedLogin:       "请先登录后再订阅",
	MsgDifmLoadFailed:           "音乐电台加载失败",
	MsgDifmEmpty:                "暂无音乐电台",
	MsgVoicelistSearchFailed:    "播客搜索失败",
	MsgVoicelistEmpty:           "未找到播客",
	MsgPodcastLoadFailed:        "播客加载失败",
	MsgPodcastEmpty:             "暂无播客",

	MsgRSSMenuTitle:         "RSS 订阅",
	MsgRSSAdd:               "+ 添加 RSS 订阅",
	MsgRSSAddPageTitle:      "添加 RSS 订阅",
	MsgRSSAddPlaceholder:    " 输入 RSS / Atom feed 地址",
	MsgRSSURLRequired:       "请输入有效的 http(s) feed 地址",
	MsgRSSAddSuccess:        "RSS 订阅已添加",
	MsgRSSAddFailed:         "RSS 订阅添加失败",
	MsgRSSLoading:           "正在加载 RSS 订阅…",
	MsgRSSLoadFailed:        "RSS 订阅加载失败",
	MsgRSSEmpty:             "该订阅暂无单集",
	MsgRSSRefreshSuccess:    "RSS 订阅已刷新",
	MsgRSSRefreshing:        "刷新中…",
	MsgRSSDeleteSuccess:     "RSS 订阅已删除",
	MsgRSSRefreshAction:     "刷新订阅",
	MsgRSSDeleteAction:      "删除订阅",
	MsgRSSUnsupportedTitle:  "无法播放 RSS 音频",
	MsgRSSUnsupportedFormat: "RSS 单集《%s》使用 %s 格式，当前播放引擎不支持；请切换播放引擎或选择其他单集",
	MsgRSSUnsupportedTag:    "当前引擎不支持",
	MsgRSSEpisodeCount:      "%d 集",
	MsgRSSTranscriptTitle:   "节目文本",
	MsgRSSChaptersTitle:     "节目章节",
	MsgRSSContentLoading:    "正在加载节目内容…",
	MsgRSSContentFailed:     "节目内容加载失败",
	MsgRSSContentEmpty:      "暂无节目文本",

	MsgLyricMarkTitle:       "歌词摘录",
	MsgLyricMarkSuccess:     "已添加到歌词本",
	MsgLyricMarkFailed:      "歌词摘录失败",
	MsgLyricMarkNoLyric:     "当前没有可摘录的歌词",
	MsgLyricMarkNeedLogin:   "请先登录后再摘录歌词",
	MsgLyricMarkUnsupported: "当前歌曲不支持歌词摘录",

	MsgTogetherTitle:            "一起听",
	MsgTogetherMatchDouble:      "匹配双人一起听",
	MsgTogetherMatchMulti:       "匹配多人一起听",
	MsgTogetherMatchSong:        "用这首歌%s",
	MsgTogetherMatchWaiting:     "正在匹配，已等待 %d 秒",
	MsgTogetherMatchCancel:      "取消匹配",
	MsgTogetherMatchNoSong:      "请先播放一首网易云歌曲，或在歌曲菜单中发起匹配",
	MsgTogetherMatchTimeout:     "匹配超时，请稍后重试或换一首歌",
	MsgTogetherCreate:           "创建房间",
	MsgTogetherJoin:             "加入房间",
	MsgTogetherLeave:            "退出房间",
	MsgTogetherCreateOK:         "房间已创建，分享房间号给好友",
	MsgTogetherCreateFailed:     "创建一起听房间失败",
	MsgTogetherJoinOK:           "已加入一起听房间",
	MsgTogetherJoinFailed:       "加入一起听房间失败",
	MsgTogetherLeaveOK:          "已退出一起听",
	MsgTogetherLeaveFailed:      "退出一起听房间失败",
	MsgTogetherNeedLogin:        "请先登录后再使用一起听",
	MsgTogetherRoom:             "房间：%s",
	MsgTogetherHistory:          "历史房间",
	MsgTogetherHistoryEmpty:     "暂无一起听记录",
	MsgTogetherHistoryFailed:    "历史房间加载失败，请重试",
	MsgTogetherHistoryLimited:   "更多一起听记录仅会员可见",
	MsgTogetherMembers:          "成员：%s",
	MsgTogetherNoRoom:           "当前未加入一起听",
	MsgTogetherJoinPage:         "加入一起听",
	MsgTogetherJoinHint:         "粘贴分享链接，或输入：roomId inviterId [multi]",
	MsgTogetherInvalidInput:     "分享链接或房间信息格式错误",
	MsgTogetherCopyLink:         "复制邀请链接",
	MsgTogetherCopyOK:           "邀请链接已复制",
	MsgTogetherCopyFailed:       "复制邀请链接失败",
	MsgTogetherCreateDouble:     "创建双人房",
	MsgTogetherCreateMulti:      "创建多人房",
	MsgTogetherJoinClipboard:    "从剪贴板加入",
	MsgTogetherClipboardEmpty:   "剪贴板中没有邀请链接",
	MsgTogetherCurrentSong:      "当前歌曲",
	MsgTogetherRefresh:          "刷新房间信息",
	MsgTogetherKindDouble:       "双人房",
	MsgTogetherKindMulti:        "多人房",
	MsgTogetherOnline:           "%d 人在线",
	MsgTogetherRoomUnavailable:  "一起听已失效或房间已满，请让好友重新邀请",
	MsgTogetherPlaybackLocked:   "多人房间正在同步播放，退出房间后可控制播放",
	MsgTogetherPlaybackReadOnly: "房间同步·只读",
	MsgTogetherSkip:             "想切歌",
	MsgTogetherSkipOK:           "已提交想切歌请求",
	MsgTogetherSkipFailed:       "想切歌请求失败",
	MsgTogetherRecommend:        "推歌到房间",
	MsgTogetherRecommendOK:      "已推歌到房间",
	MsgTogetherRecommendFailed:  "推歌失败",
}

// Resolve interface symbols at lookup time, not when the catalog is registered.
var zhDynamicMessages = map[model.MessageID]func() string{
	model.MsgLoading:           func() string { return "加载中" + symbol.Get(symbol.Ellipsis) },
	MsgLoginCookieVerifying:    func() string { return "正在验证 Cookie" + symbol.Get(symbol.Ellipsis) },
	MsgLoginWebviewWaiting:     func() string { return "请在打开的窗口中完成登录" + symbol.Get(symbol.Ellipsis) },
	MsgLoginWebviewVerifying:   func() string { return "正在验证登录信息" + symbol.Get(symbol.Ellipsis) },
	MsgQRLoginGenerating:       func() string { return "正在生成二维码，请稍候" + symbol.Get(symbol.Ellipsis) },
	MsgQRLoginWaitingScan:      func() string { return "等待扫码" + symbol.Get(symbol.Ellipsis) },
	MsgOperationDownloading:    func() string { return "正在下载，请稍候" + symbol.Get(symbol.Ellipsis) },
	MsgCommentInputPlaceholder: func() string { return " 说点什么" + symbol.Get(symbol.Ellipsis) },
	MsgCommentPreviewMore:      func() string { return symbol.Get(symbol.Ellipsis) + " 按 v 查看全文" },
	MsgCommentListHint: func() string {
		return strings.Join([]string{"Enter 回复/展开", "v 详情", "l 点赞", "c 复制", "x 删除", "s 排序", "R 刷新", "b 返回"}, " "+symbol.Get(symbol.Separator)+" ")
	},
	MsgStylePreferenceHint: func() string {
		return strings.Join([]string{"space 切换", "s 使用当前分类", "h/l 切换分类", "esc 返回"}, " "+symbol.Get(symbol.Separator)+" ")
	},
}

// SetupI18n 将中文文案注册到 foxful-cli 的默认 Catalog，并按 locale 选择界面语言。
// locale 为空时默认使用中文（zh），以匹配 go-musicfox 的中文界面。
func SetupI18n(locale string) {
	model.DefaultCatalog().Register("zh", zhMessages)
	model.DefaultCatalog().RegisterDynamic("zh", zhDynamicMessages)
	if locale == "" {
		locale = "zh"
	}
	model.SetLocale(locale)
}
