package ui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/internal/ui/playback"
)

func roomText(s string) string {
	return strings.Join(strings.Fields(commentFlat(s)), " ")
}

func roomKindLabel(s together.RoomSnapshot) string {
	if s.Kind == together.KindDouble {
		return model.T(MsgTogetherKindDouble)
	}
	switch s.RoomBizType {
	case 1:
		return "私密多人房"
	case 2:
		return "公开多人房"
	case 3:
		return "匹配多人房"
	}
	return model.T(MsgTogetherKindMulti)
}

func roomLine(title, subtitle string, width int) string {
	subtitleWidth := ansi.StringWidth(subtitle)
	if subtitleWidth == 0 || width-subtitleWidth < 5 {
		return truncateDisplay(title, width)
	}
	return truncateDisplay(title, width-subtitleWidth-2) + "  " + subtitle
}

func (p *TogetherRoomPage) recommender() string {
	s := p.snapshot
	if s.RecommenderID <= 0 {
		return ""
	}
	if s.RecommenderID == p.userID {
		return "推荐：我"
	}
	for _, member := range s.Members {
		if member.UserID == s.RecommenderID {
			if name := roomText(member.Nickname); name != "" {
				return "推荐：" + name
			}
		}
	}
	return "推荐：" + strconv.FormatInt(s.RecommenderID, 10)
}

func (p *TogetherRoomPage) playbackLines(width, height int) []string {
	if height <= 0 {
		return nil
	}
	s := p.snapshot
	ss := style.CurrentStyleSet()
	if s.SongID <= 0 {
		return []string{ss.Muted.Render("等待播放歌曲")}
	}
	lines := make([]string, 0, 3)
	title := roomText(s.SongName)
	if title == "" {
		title = fmt.Sprintf("歌曲 %d", s.SongID)
	}
	// A new room song may be announced before the local playlist switches.
	album := ""
	if song := p.n.player.CurSong(); song.Id == s.SongID {
		album = roomText(song.Album.Name)
	}
	artist := roomText(s.Artists)
	metadata := playback.SongLine(title, artist, album)
	from := p.recommender()
	if from != "" {
		from = truncateDisplay(from, width/3)
		if album != "" && ansi.StringWidth(metadata)+2+ansi.StringWidth(from) > width {
			metadata = playback.SongLine(title, artist, "")
		}
		if width >= 28 {
			metadata = roomLine(metadata, ss.Muted.Render(from), width)
		}
	}
	lines = append(lines, metadata)
	if height >= 2 {
		if height >= 10 {
			lines = append(lines, "")
		}
		var progress string
		if s.Duration > 0 {
			progress, _ = p.progress.Render(min(width, 72), s.SongID, s.Progress, s.Duration, themePrimaryStyle(), p.n.spectrumRenderer.ramp)
		} else {
			// Missing duration in a room snapshot does not imply a live stream.
			progress = themePrimaryStyle().Render(podcastChapterTimeText(max(0, s.Progress)))
		}
		lines = append(lines, progress)
	}
	return lines
}

func (p *TogetherRoomPage) memberLine(width int) string {
	const label = "在线成员: "
	heading := themePrimaryStyle().Render(truncateDisplay(label, width))
	available := width - ansi.StringWidth(label)
	if available <= 0 {
		return heading
	}
	var names strings.Builder
	used := 0
	for _, user := range p.snapshot.Members {
		name := roomText(user.Nickname)
		if name == "" {
			name = fmt.Sprintf("用户 %d", user.UserID)
		}
		if used > 0 {
			names.WriteString(" | ")
			used += 3
		}
		names.WriteString(name)
		used += ansi.StringWidth(name)
		if used > available {
			break
		}
	}
	if names.Len() == 0 {
		names.WriteString("暂无成员信息")
	}
	return heading + style.CurrentStyleSet().Muted.Render(truncateDisplay(names.String(), available))
}

func (p *TogetherRoomPage) queueLine(index, width int) string {
	ss := style.CurrentStyleSet()
	if index == 0 {
		title := "接下来"
		if p.snapshot.Kind == together.KindMulti {
			title = "待播歌曲"
			loaded := len(p.queue.Entries)
			switch count := p.snapshot.WaitSongCount; {
			case p.queue.HasMore && count > loaded:
				title += fmt.Sprintf("  %d/%d 首", loaded, count)
			case p.queue.HasMore:
				title += fmt.Sprintf("  已加载 %d 首", loaded)
			case p.queueLoaded:
				title += fmt.Sprintf("  %d 首", loaded)
			case count > 0:
				title += fmt.Sprintf("  %d 首", count)
			}
		}
		if p.queueFailed {
			title += "  加载失败"
		}
		return themePrimaryStyle().Bold(true).Render(title)
	}
	if p.snapshot.Kind == together.KindDouble {
		if song, err := p.n.player.playlistManager.PeekNextSong(); err == nil && song.Id > 0 {
			return ss.MenuItem.Render(roomText(songWindowTitle(song, song.Name)))
		}
		return ss.Muted.Render("暂无下一首")
	}
	action := roomEntry + roomAction(index-1)
	rowStyle := ss.MenuItem
	if p.focus == action {
		rowStyle = ss.SelectedItem
	} else if p.hover == action {
		rowStyle = ss.MenuItemHover
	}
	if p.queueRetry() && index > len(p.queue.Entries) {
		return rowStyle.Render("加载失败，点击重试")
	}
	if len(p.queue.Entries) == 0 {
		label := "暂无待播歌曲"
		if p.queueFailed {
			label = "待播歌曲加载失败"
		} else if !p.queueLoaded || p.queue.HasMore {
			label = "正在读取待播列表" + symbol.Get(symbol.Ellipsis)
		}
		return ss.Muted.Render(label)
	}
	entry := p.queue.Entries[index-1]
	name := roomText(entry.Song.Name)
	if artist := roomText(entry.Song.ArtistName()); artist != "" {
		name += " - " + artist
	}
	who := roomText(entry.Recommender)
	if entry.SelfRecommended || (entry.UserID != 0 && entry.UserID == p.userID) {
		who = "我"
	}
	if entry.UpCount > 0 {
		if who != "" {
			who += "  "
		}
		who += fmt.Sprintf("顶 %d", entry.UpCount)
	}
	if entry.Uped {
		who = strings.TrimSpace(who + "  已顶")
	}
	return roomLine(ss.Muted.Render(fmt.Sprintf("%02d  ", index))+rowStyle.Render(name), ss.Muted.Render(truncateDisplay(who, width/2)), width)
}

// Each column needs room for the index, title and recommender.
const roomColumnGap = 3

func (p *TogetherRoomPage) queueGridLine(row, x, y, width int) string {
	columns := p.columns()
	start := row * columns
	if start >= len(p.queue.Entries) {
		line := truncateDisplay(p.queueLine(len(p.queue.Entries)+1, width), width)
		if p.queueRetry() {
			p.hits = append(p.hits, roomHit{roomEntry + roomAction(len(p.queue.Entries)), x, y, ansi.StringWidth(line)})
		}
		return line
	}
	stride := (width + roomColumnGap) / columns
	var line strings.Builder
	used := 0
	for i := start; i < min(start+columns, len(p.queue.Entries)); i++ {
		left := (i - start) * stride
		cell := p.queueLine(i+1, stride-roomColumnGap)
		line.WriteString(strings.Repeat(" ", left-used))
		line.WriteString(cell)
		cells := ansi.StringWidth(cell)
		p.hits = append(p.hits, roomHit{roomEntry + roomAction(i), x + left, y, cells})
		used = left + cells
	}
	return line.String()
}

// Reserve one fixed row for the members above the actions.
func (p *TogetherRoomPage) writeDetails(x, y, width, height int, write func(string)) {
	headerRows := 1
	if height >= 6 {
		headerRows++
	}
	showMembers := height >= 3
	gap := height >= headerRows+3
	queueHeight := height
	if showMembers {
		queueHeight--
	}
	if gap {
		queueHeight--
	}
	p.detailHeight = queueHeight
	if queueHeight > headerRows {
		write(p.queueLine(0, width))
		if headerRows == 2 {
			write("")
		}
		p.detailHeight -= headerRows
		y += headerRows
	}
	p.queueColumns = max(1, min(len(p.queue.Entries), (width+roomColumnGap)/(30+roomColumnGap)))
	rows := max(1, p.gridRows())
	p.maxOffset = max(0, rows-p.detailHeight)
	if p.focus >= roomEntry && int(p.focus-roomEntry) < p.queueItems() {
		p.revealQueue(int(p.focus - roomEntry))
	}
	p.offset = min(p.offset, p.maxOffset)
	for row := range p.detailHeight {
		if i := p.offset + row; i < rows {
			write(p.queueGridLine(i, x, y+row, width))
		} else {
			write("")
		}
	}
	if gap {
		write("")
	}
	if showMembers {
		write(p.memberLine(width))
	}
}

func (p *TogetherRoomPage) buildButtons() {
	p.buttons = p.buttons[:0]
	add := func(action roomAction, icon symbol.Key, label string, navigate bool) {
		p.buttons = append(p.buttons, roomButton{action, pageSymbolPrefix(icon) + label, navigate})
	}
	if p.snapshot.Kind == together.KindMulti {
		add(roomRecommend, symbol.AddToPlaylist, model.T(MsgTogetherRecommend), true)
		add(roomSkip, symbol.TogetherSkip, model.T(MsgTogetherSkip), false)
	} else if p.snapshot.SongID > 0 {
		add(roomPrevious, symbol.Previous, "上一曲", false)
		if p.snapshot.Playing {
			add(roomToggle, symbol.Pause, "暂停", false)
		} else {
			add(roomToggle, symbol.Play, "继续播放", false)
		}
		add(roomNext, symbol.Next, "下一曲", false)
	}
	if p.canOpenPlayer() {
		add(roomPlayer, symbol.Playing, "播放页", true)
	}
	add(roomCopy, symbol.Copy, model.T(MsgTogetherCopyLink), false)
	add(roomRefresh, symbol.Refresh, model.T(MsgTogetherRefresh), false)
	add(roomLeave, symbol.Close, model.T(MsgTogetherLeave), false)
	if p.focus >= roomEntry && (int(p.focus-roomEntry) < p.queueItems() || !p.queueLoaded) {
		return
	}
	for _, b := range p.buttons {
		if b.action == p.focus {
			return
		}
	}
	p.focus = p.buttons[0].action
}

func (p *TogetherRoomPage) buttonLines(width, maxRows int) []string {
	p.buildButtons()
	start := len(p.hits)
	var lines []string
	focused := 0
	for buttons := p.buttons; len(buttons) > 0; {
		// Measure cells before styling and keep room management on its own row.
		count, used := 0, 0
		for _, b := range buttons {
			cells := min(width, ansi.StringWidth(b.label)+4)
			if count > 0 && (b.action == roomCopy || used+count+cells > width) {
				if count == 3 && b.action == roomPlayer {
					// Wrap double-room transport controls into two pairs.
					count--
					used -= ansi.StringWidth(buttons[count].label) + 4
				}
				break
			}
			used += cells
			count++
		}
		var line strings.Builder
		space := width - used
		x := 0
		for i, b := range buttons[:count] {
			gap := 0
			if count == 1 {
				gap = space / 2
			} else if i > 0 {
				gap = space*i/(count-1) - space*(i-1)/(count-1)
			}
			line.WriteString(strings.Repeat(" ", gap))
			x += gap
			label := truncateDisplay(b.label, width-4)
			var text string
			switch {
			case width < 6:
				text = themePrimaryStyle().Render(truncateDisplay(b.label, width))
			case b.action == p.hover:
				text = pageButtonHoverView(label, b.navigate)
			default:
				text = pageButton(label, b.action == p.focus)
			}
			line.WriteString(text)
			if b.action == p.focus {
				focused = len(lines)
			}
			cells := ansi.StringWidth(text)
			p.hits = append(p.hits, roomHit{b.action, x, len(lines), cells})
			x += cells
		}
		lines = append(lines, line.String())
		buttons = buttons[count:]
	}
	first := max(0, focused-maxRows+1)
	end := min(len(lines), first+maxRows)
	hits := p.hits[:start]
	for _, hit := range p.hits[start:] {
		if hit.y >= first && hit.y < end {
			hit.y -= first
			hits = append(hits, hit)
		}
	}
	p.hits = hits
	return lines[first:end]
}

func (p *TogetherRoomPage) View(a *model.App) string {
	w, h := a.WindowWidth(), a.WindowHeight()
	p.hits = p.hits[:0]
	if w <= 0 || h <= 0 {
		return ""
	}
	ss := style.CurrentStyleSet()
	main := a.MustMain()
	width := max(1, min(w-4, 96))
	x := (w - width) / 2
	pad := strings.Repeat(" ", x)
	var out strings.Builder
	top := 0
	p.showBar = h >= 9 && (configs.AppConfig.Theme.ShowTitle || pageHasTopBreadcrumb(main))
	if p.showBar {
		out.WriteString(ansi.Truncate(strings.TrimSuffix(pageTitleView(a, main, &top), "\n"), w, "") + "\n")
	}
	s := p.snapshot
	icon := symbol.TogetherDouble
	if s.Kind == together.KindMulti {
		icon = symbol.TogetherMulti
	}
	subtitle := roomKindLabel(s) + " · " + model.Tf(MsgTogetherOnline, s.OnlineCount)
	heading := &model.MenuItem{Title: pageSymbolPrefix(icon) + model.T(MsgTogetherTitle), Subtitle: subtitle}
	row := top
	if h >= 18 {
		row++
	}
	out.WriteString(pageMenuTitleViewWithBackAtRow(a, main, &top, heading, p.hover == roomBack, x, row))
	write := func(line string) {
		if top+1 >= h {
			return
		}
		out.WriteByte('\n')
		top++
		if line != "" {
			out.WriteString(pad)
			out.WriteString(truncateDisplay(line, width))
		}
	}
	if p.leaving {
		write(ss.Muted.Render("正在退出房间" + symbol.Get(symbol.Ellipsis)))
		return finishCustomPageView(&out, a)
	}
	if !p.active() {
		write(ss.Muted.Render(model.T(MsgTogetherNoRoom)))
		return finishCustomPageView(&out, a)
	}
	if p.chat != nil {
		if h-top >= 18 {
			write("")
		}
		if h-top >= 4 {
			tabs := p.chatTabs(x, top+1, width)
			if p.chatOpen && s.SongID > 0 && width-ansi.StringWidth(tabs) >= 28 {
				state := types.Paused
				if s.Playing {
					state = types.Playing
				}
				song := truncateDisplay(playbarStateText(state)+roomText(s.SongName), width-ansi.StringWidth(tabs)-4)
				tabs += strings.Repeat(" ", width-ansi.StringWidth(tabs)-ansi.StringWidth(song)) + ss.Muted.Render(song)
			}
			write(tabs)
		}
		if p.chatOpen {
			if h-top >= 12 {
				write("")
			}
			p.hits = append(p.hits, roomHit{roomBack, pageBackButtonStart(w, x), row, pageBackButtonVisibleWidth(w, pageBackButtonStart(w, x))})
			p.chatView(a, x, top+1, width, h-top-1, write)
			return finishCustomPageView(&out, a)
		}
	}
	// buttonLines uses local coordinates for the footer before translating hits.
	prefixHits := len(p.hits)
	buttons := p.buttonLines(width, max(1, min(4, h/4)))
	footer := len(buttons)
	if h >= 9 {
		footer++
	}
	remaining := max(0, h-top-1-footer)
	if remaining >= 9 {
		write("")
		remaining--
	}
	for _, line := range p.playbackLines(width, remaining) {
		if cells := ansi.StringWidth(line); cells > 0 && cells < width {
			line = strings.Repeat(" ", (width-cells)/2) + line
		}
		write(line)
		remaining--
	}
	if remaining >= 5 {
		write("")
		remaining--
	}
	if h == 1 {
		p.hits = p.hits[:0]
	}
	for i := prefixHits; i < len(p.hits); i++ {
		p.hits[i].x += x
		p.hits[i].y += h - len(buttons)
	}
	p.writeDetails(x, top+1, width, remaining, write)
	if h >= 9 {
		write(ss.Muted.Render(p.tips))
	}
	p.hits = append(p.hits, roomHit{roomBack, pageBackButtonStart(w, x), row, pageBackButtonVisibleWidth(w, pageBackButtonStart(w, x))})
	for _, line := range buttons {
		write(line)
	}
	return finishCustomPageView(&out, a)
}
