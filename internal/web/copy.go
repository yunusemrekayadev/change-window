package web

import (
	"fmt"
	"time"
)

var stringsByLanguage = map[string][2]string{
	"brand":             {"Change Window", "Bakım Takvimi"},
	"skip":              {"Skip to main content", "Ana içeriğe geç"},
	"nav":               {"Workspace navigation", "Çalışma alanı menüsü"},
	"locale":            {"Interface language", "Arayüz dili"},
	"overview":          {"Overview", "Genel bakış"},
	"schedule":          {"Schedule", "Takvim"},
	"new":               {"Request window", "Bakım talebi oluştur"},
	"sign_in":           {"Sign in", "Giriş yap"},
	"sign_out":          {"Sign out", "Çıkış yap"},
	"username":          {"Username", "Kullanıcı adı"},
	"password":          {"Password", "Şifre"},
	"login_title":       {"Sign in to Change Window", "Bakım Takvimi’ne giriş yapın"},
	"login_intro":       {"Plan maintenance and review requests across services and time zones.", "Hizmetler ve saat dilimleri arasında bakım planlayın ve talepleri inceleyin."},
	"demo":              {"Demo workspace", "Demo çalışma alanı"},
	"demo_help":         {"Use the requester or approver credentials from your local setup.", "Yerel kurulumunuzdaki talep sahibi veya onaylayan bilgilerini kullanın."},
	"requester":         {"Requester", "Talep sahibi"},
	"approver":          {"Approver", "Onaylayan"},
	"system":            {"System", "Sistem"},
	"heading":           {"Maintenance overview", "Bakıma genel bakış"},
	"intro":             {"Review upcoming maintenance, pending requests, and schedule conflicts.", "Yaklaşan bakımları, bekleyen talepleri ve takvim çakışmalarını inceleyin."},
	"hero":              {"Plan changes with a clear schedule.", "Bakım çalışmalarını net bir takvimle planlayın."},
	"hero_body":         {"Give teams a shared view of maintenance windows and their approvals.", "Bakım aralıklarını ve onay durumlarını ekiplerle paylaşın."},
	"browse":            {"View maintenance schedule", "Bakım takvimini görüntüle"},
	"approved_windows":  {"Upcoming approvals", "Yaklaşan onaylı bakımlar"},
	"pending_requests":  {"Pending review", "İnceleme bekliyor"},
	"conflict_requests": {"Requests with conflicts", "Çakışan talepler"},
	"tracked_services":  {"Tracked services", "İzlenen hizmetler"},
	"schedule_intro":    {"Search maintenance windows and view them in your preferred time zone.", "Bakım aralıklarını arayın ve tercih ettiğiniz saat diliminde görüntüleyin."},
	"scheduled_changes": {"Maintenance schedule", "Bakım takvimi"},
	"search":            {"Search changes", "Bakım ara"},
	"search_hint":       {"Title, reference, or service", "Başlık, kayıt numarası veya hizmet"},
	"service":           {"Service", "Hizmet"},
	"all_services":      {"All services", "Tüm hizmetler"},
	"state":             {"Status", "Durum"},
	"all_states":        {"All statuses", "Tüm durumlar"},
	"zone":              {"Time zone", "Saat dilimi"},
	"apply":             {"Apply filters", "Filtrele"},
	"clear":             {"Clear filters", "Filtreleri temizle"},
	"change":            {"Change", "Bakım"},
	"window":            {"Window", "Bakım aralığı"},
	"impact":            {"Impact", "Etki"},
	"empty":             {"No windows match these filters.", "Bu filtrelerle eşleşen bakım aralığı yok."},
	"pending":           {"Pending", "Bekliyor"},
	"approved":          {"Approved", "Onaylandı"},
	"declined":          {"Declined", "Reddedildi"},
	"cancelled":         {"Cancelled", "İptal edildi"},
	"low":               {"Low", "Düşük"},
	"medium":            {"Medium", "Orta"},
	"high":              {"High", "Yüksek"},
	"overlap":           {"Schedule conflict", "Takvim çakışması"},
	"conflict_detail":   {"This request overlaps an approved window for the same service.", "Bu talep aynı hizmet için onaylanmış bir bakım aralığıyla çakışıyor."},
	"conflict":          {"An approved window already overlaps this time for the service.", "Hizmet için bu saatlerle çakışan onaylı bir bakım var."},
	"new_intro":         {"Choose the service and time, then record the expected impact and rollback plan.", "Hizmeti ve zamanı seçin, beklenen etkiyi ve geri alma planını kaydedin."},
	"title":             {"Change title", "Bakım başlığı"},
	"start":             {"Starts at", "Başlangıç"},
	"end":               {"Ends at", "Bitiş"},
	"reason":            {"Reason for change", "Bakım gerekçesi"},
	"rollback":          {"Rollback plan", "Geri alma planı"},
	"zone_help":         {"Use UTC for ambiguous daylight-saving times.", "Yaz saati uygulaması nedeniyle belirsiz saatler için UTC kullanın."},
	"submit":            {"Submit request", "Talebi gönder"},
	"back":              {"Back to schedule", "Takvime dön"},
	"review":            {"Record a decision", "Karar kaydet"},
	"approve":           {"Approve window", "Bakımı onayla"},
	"decline":           {"Decline request", "Talebi reddet"},
	"cancel":            {"Cancel window", "Bakımı iptal et"},
	"note":              {"Decision note", "Karar notu"},
	"history":           {"Approval history", "Onay geçmişi"},
	"details":           {"Change details", "Bakım ayrıntıları"},
	"submitted":         {"Request submitted", "Talep gönderildi"},
	"updated":           {"Decision recorded.", "Karar kaydedildi."},
	"by":                {"Requested by", "Talep eden"},
	"no_history":        {"No events recorded.", "Henüz işlem kaydedilmedi."},
	"not_found":         {"The requested window is unavailable.", "İstenen bakım aralığı bulunamadı."},
	"forbidden":         {"Your role or session does not allow this action.", "Rolünüz veya oturumunuz bu işleme izin vermiyor."},
	"error_title":       {"This page is unavailable", "Bu sayfaya erişilemiyor"},
	"unavailable":       {"The service is temporarily unavailable.", "Hizmet geçici olarak kullanılamıyor."},
	"stale":             {"This request has changed or the window has already started.", "Talep değişti veya bakım aralığı başladı."},
	"invalid":           {"Check the required fields and their lengths.", "Zorunlu alanları ve uzunluklarını kontrol edin."},
	"date_invalid":      {"Use a future start time and a window of up to 24 hours. Use UTC if the local time is skipped or ambiguous.", "Gelecekte bir başlangıç ve en fazla 24 saatlik bir aralık seçin. Yerel saat atlanmış veya belirsizse UTC kullanın."},
	"login_invalid":     {"Check your username and password.", "Kullanıcı adınızı ve şifrenizi kontrol edin."},
	"limited":           {"Too many attempts. Try again in a minute.", "Çok fazla giriş denemesi. Bir dakika sonra tekrar deneyin."},
}

func translate(language, key string) string {
	value, ok := stringsByLanguage[key]
	if !ok {
		return key
	}
	if language == "tr" {
		return value[1]
	}
	return value[0]
}

var monthsTR = [...]string{"Oca", "Şub", "Mar", "Nis", "May", "Haz", "Tem", "Ağu", "Eyl", "Eki", "Kas", "Ara"}

func date(at time.Time, zone, language string) string {
	location, err := time.LoadLocation(zone)
	if err != nil {
		location = time.UTC
	}
	local := at.In(location)
	if language == "tr" {
		return fmt.Sprintf("%02d %s %d · %s", local.Day(), monthsTR[local.Month()-1], local.Year(), local.Format("15:04"))
	}
	return local.Format("02 Jan 2006 · 15:04")
}

func window(start, end time.Time, zone, language string) string {
	location, err := time.LoadLocation(zone)
	if err != nil {
		location = time.UTC
	}
	if start.In(location).Format("2006-01-02") == end.In(location).Format("2006-01-02") {
		return date(start, zone, language) + "–" + end.In(location).Format("15:04")
	}
	return date(start, zone, language) + " → " + date(end, zone, language)
}

func label(value int16) string { return fmt.Sprint(value) }
