package handles

import (
	"errors"
	"math"
	"net/http"
	stdpath "path"
	"strconv"
	"time"

	"github.com/alist-org/alist/v3/internal/db"
	shareauth "github.com/alist-org/alist/v3/internal/share"

	"github.com/alist-org/alist/v3/internal/fs"
	"github.com/alist-org/alist/v3/server/common"
	"github.com/gin-gonic/gin"
	log "github.com/sirupsen/logrus"
	"gorm.io/gorm"
)

// shareAuthLimiter bounds online password guessing against public share links.
// It is process-wide and intentionally not persisted: a restart clearing the
// counters is an acceptable trade-off, while a full table of attempts in the
// database would be a new abuse vector.
var shareAuthLimiter = shareauth.NewAuthLimiter()

// ConfigureShareAuthLimiter applies fn to the process-wide share authentication
// limiter. It is the supported way to tune the guessing budget for a deployment
// (for example to tighten the limits on an internet-facing instance) and to
// skip the response penalty in tests.
func ConfigureShareAuthLimiter(fn func(*shareauth.AuthLimiter)) {
	if fn == nil {
		return
	}
	fn(shareAuthLimiter)
}

// ResetShareAuthLimiter installs a fresh limiter, dropping every counter. It is
// meant for tests that need isolated state; at runtime a restart is the natural
// equivalent.
func ResetShareAuthLimiter() {
	shareAuthLimiter = shareauth.NewAuthLimiter()
}

// bindPublicShareReq keeps struct, field and validator details out of the
// public response; they stay in the server log.
// maxPublicShareBodyBytes bounds public share request bodies. These routes are
// unauthenticated, so an unbounded JSON body would let anyone consume memory
// before the handler even validates the fields.
const maxPublicShareBodyBytes = 64 * 1024

func bindPublicShareReq(c *gin.Context, req any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxPublicShareBodyBytes)
	if err := c.ShouldBind(req); err != nil {
		log.Warnf("public share request rejected: %v", err)
		common.ErrorStrResp(c, "invalid request", 400)
		return false
	}
	return true
}

// writeShareLookupError answers a failed share lookup without leaking the
// database error: a missing share is a plain 404, anything else is a 500.
func writeShareLookupError(c *gin.Context, err error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		common.ErrorStrResp(c, "share not found", 404)
		return
	}
	common.ErrorResp(c, err, 500, true)
}

// writeShareClaimError answers a failed attempt to claim an access slot.
//
// Not found means the row vanished between the availability check and the claim:
// a self-destructing share was just read by a concurrent request, or the owner
// deleted it. Either way the caller gets a clean 404, never a 500.
func writeShareClaimError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, db.ErrShareConsumed):
		common.ErrorStrResp(c, "share has been consumed", 410)
	case errors.Is(err, gorm.ErrRecordNotFound):
		common.ErrorStrResp(c, "share not found", 404)
	default:
		common.ErrorResp(c, err, 500, true)
	}
}

func GetPublicShareInfo(c *gin.Context) {
	shareID := c.Query("share_id")
	if shareID == "" {
		common.ErrorStrResp(c, "share_id is required", 400)
		return
	}
	share, err := db.GetShareByShareID(shareID)
	if err != nil {
		writeShareLookupError(c, err)
		return
	}
	if !ensureShareAvailable(c, share) {
		return
	}
	token := getShareAccessToken(c, "")
	authed := !share.HasPassword()
	if share.HasPassword() && token != "" {
		authed = shareauth.VerifyAccess(share, token) == nil
	}
	if authed {
		_ = db.TouchShareView(share.ShareID)
	}
	resp := PublicShareInfoResp{
		ShareID:       share.ShareID,
		IsDir:         share.IsDir,
		HasPassword:   share.HasPassword(),
		BurnAfterRead: share.BurnAfterRead,
		AccessLimit:   share.EffectiveAccessLimit(),
		AllowPreview:  share.AllowPreview,
		AllowDownload: share.AllowDownload,
		Authed:        authed,
		ExpiresAt:     share.ExpiresAt,
	}
	// A password-protected share discloses its name and usage metadata only to
	// callers that already proved knowledge of the password.
	if authed {
		resp.Name = share.Name
		resp.AccessCount = share.AccessCount
		resp.RemainingAccesses = share.RemainingAccesses()
		resp.ConsumedAt = share.ConsumedAt
		resp.CreatedAt = share.CreatedAt
	}
	common.SuccessResp(c, resp)
}

func AuthPublicShare(c *gin.Context) {
	var req ShareAuthReq
	if !bindPublicShareReq(c, &req) {
		return
	}
	// Reject malformed share ids before touching the limiter or the database:
	// unauthenticated callers could otherwise store arbitrarily long unique ids
	// in the limiter maps.
	if !shareIDPattern.MatchString(req.ShareID) {
		common.ErrorStrResp(c, "password is incorrect", 403)
		return
	}
	// Bound online password guessing before touching the database. A locked key
	// is answered with 429 and no hint about whether the share exists.
	limitKey := shareAuthLimitKey(c, req.ShareID)
	if blocked, wait := shareAuthLimiter.Blocked(limitKey, req.ShareID); blocked {
		c.Header("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		common.ErrorStrResp(c, "too many failed password attempts, try again later", 429)
		return
	}
	share, err := db.GetShareByShareID(req.ShareID)
	if err != nil {
		// Count unknown ids too, otherwise an attacker could enumerate share
		// ids for free. The response and delay stay identical to a wrong
		// password so existence is not leaked.
		delay, _ := shareAuthLimiter.Failure(limitKey, req.ShareID)
		shareAuthLimiter.ApplyDelay(delay)
		common.ErrorStrResp(c, "password is incorrect", 403)
		return
	}
	if !ensureShareAvailable(c, share) {
		return
	}
	if !sharePasswordMatched(share, req.Password) {
		delay, _ := shareAuthLimiter.Failure(limitKey, req.ShareID)
		shareAuthLimiter.ApplyDelay(delay)
		common.ErrorStrResp(c, "password is incorrect", 403)
		return
	}
	shareAuthLimiter.Success(limitKey)
	token := ""
	if share.HasPassword() {
		ttl := shareAccessTokenLifetime
		if share.ExpiresAt != nil {
			remaining := time.Until(*share.ExpiresAt)
			if remaining <= 0 {
				common.ErrorStrResp(c, "share is expired", 410)
				return
			}
			if remaining < ttl {
				ttl = remaining
			}
		}
		token = shareauth.SignAccess(share, ttl)
	}
	_ = db.TouchShareView(share.ShareID)
	common.SuccessResp(c, gin.H{"token": token})
}

// shareAuthLimitKey identifies one guessing budget. The share id is part of the
// key so that a lockout on one link never affects another, and the client IP is
// part of it so that one source cannot spend the whole share-wide budget.
func shareAuthLimitKey(c *gin.Context, shareID string) string {
	return shareID + "|" + c.ClientIP()
}

func ListPublicShare(c *gin.Context) {
	var req PublicShareListReq
	if !bindPublicShareReq(c, &req) {
		return
	}
	if !shareIDPattern.MatchString(req.ShareID) {
		common.ErrorStrResp(c, "share not found", 404)
		return
	}
	req.Page, req.PerPage = normalizeListPage(req.Page, req.PerPage)
	share, err := db.GetShareByShareID(req.ShareID)
	if err != nil {
		writeShareLookupError(c, err)
		return
	}
	if !ensureShareAvailable(c, share) {
		return
	}
	token := getShareAccessToken(c, req.Token)
	if !ensureShareAccess(c, share, token) {
		return
	}
	targetPath, relPath, err := resolveShareTarget(share, req.Path)
	if err != nil {
		common.ErrorResp(c, err, 400)
		return
	}
	obj, err := fs.Get(c, targetPath, &fs.GetArgs{})
	if err != nil {
		common.ErrorResp(c, err, 404)
		return
	}
	if !obj.IsDir() {
		common.ErrorStrResp(c, "path is not a directory", 400)
		return
	}
	objs, err := fs.List(c, targetPath, &fs.ListArgs{})
	if err != nil {
		common.ErrorResp(c, err, 500)
		return
	}
	total, pageObjs := pagination(objs, &req.PageReq)
	content := make([]PublicShareObjResp, 0, len(pageObjs))
	for _, item := range pageObjs {
		itemRelPath := relPath
		if itemRelPath == "/" {
			itemRelPath = stdpath.Join("/", item.GetName())
		} else {
			itemRelPath = stdpath.Join(relPath, item.GetName())
		}
		itemTargetPath, _, err := resolveShareTarget(share, itemRelPath)
		if err != nil {
			continue
		}
		content = append(content, toPublicShareObjResp(c, share, item, itemTargetPath, itemRelPath, token))
	}
	common.SuccessResp(c, PublicShareListResp{
		Content:    content,
		Total:      int64(total),
		Page:       req.Page,
		PerPage:    req.PerPage,
		HasMore:    req.PerPage != AllPerPage && req.Page*req.PerPage < total,
		PagesTotal: calcPagesTotal(total, req.PerPage),
	})
}

func GetPublicShare(c *gin.Context) {
	var req PublicShareReq
	if !bindPublicShareReq(c, &req) {
		return
	}
	if !shareIDPattern.MatchString(req.ShareID) {
		common.ErrorStrResp(c, "share not found", 404)
		return
	}
	share, err := db.GetShareByShareID(req.ShareID)
	if err != nil {
		writeShareLookupError(c, err)
		return
	}
	if !ensureShareAvailable(c, share) {
		return
	}
	token := getShareAccessToken(c, req.Token)
	if !ensureShareAccess(c, share, token) {
		return
	}
	targetPath, relPath, err := resolveShareTarget(share, req.Path)
	if err != nil {
		common.ErrorResp(c, err, 400)
		return
	}
	obj, err := fs.Get(c, targetPath, &fs.GetArgs{})
	if err != nil {
		common.ErrorResp(c, err, 404)
		return
	}
	provider := "unknown"
	storage, storageErr := fs.GetStorage(targetPath, &fs.GetStoragesArgs{})
	if storageErr == nil {
		provider = storage.GetStorage().Driver
	}
	common.SuccessResp(c, PublicShareGetResp{
		Item:     toPublicShareObjResp(c, share, obj, targetPath, relPath, token),
		Provider: provider,
	})
}

func ShareDown(c *gin.Context) {
	share, err := db.GetShareByShareID(c.Param("share_id"))
	if err != nil {
		writeShareLookupError(c, err)
		return
	}
	if !ensureShareAvailable(c, share) {
		return
	}
	if !share.AllowDownload {
		common.ErrorStrResp(c, "download is not allowed", 403)
		return
	}
	token := getShareAccessToken(c, "")
	if !ensureShareAccess(c, share, token) {
		return
	}
	targetPath, _, err := resolveShareWildcardTarget(share, c.Param("path"))
	if err != nil {
		common.ErrorResp(c, err, 400)
		return
	}
	obj, err := fs.Get(c, targetPath, &fs.GetArgs{})
	if err != nil {
		common.ErrorResp(c, err, 404)
		return
	}
	if obj.IsDir() {
		common.ErrorStrResp(c, "directory download is not supported", 400)
		return
	}
	if shouldTrackShareContentAccess(c) {
		_ = db.TouchShareDownload(share.ShareID)
		if err := recordShareAccess(share); err != nil {
			writeShareClaimError(c, err)
			return
		}
	}
	c.Set("path", targetPath)
	Down(c)
}

func ShareProxy(c *gin.Context) {
	share, err := db.GetShareByShareID(c.Param("share_id"))
	if err != nil {
		writeShareLookupError(c, err)
		return
	}
	if !ensureShareAvailable(c, share) {
		return
	}
	if !share.AllowPreview {
		common.ErrorStrResp(c, "preview is not allowed", 403)
		return
	}
	token := getShareAccessToken(c, "")
	if !ensureShareAccess(c, share, token) {
		return
	}
	targetPath, _, err := resolveShareWildcardTarget(share, c.Param("path"))
	if err != nil {
		common.ErrorResp(c, err, 400)
		return
	}
	obj, err := fs.Get(c, targetPath, &fs.GetArgs{})
	if err != nil {
		common.ErrorResp(c, err, 404)
		return
	}
	if obj.IsDir() {
		common.ErrorStrResp(c, "directory preview is not supported", 400)
		return
	}
	if shouldTrackShareContentAccess(c) {
		if err := recordShareAccess(share); err != nil {
			writeShareClaimError(c, err)
			return
		}
	}
	c.Set("path", targetPath)
	Proxy(c)
}
