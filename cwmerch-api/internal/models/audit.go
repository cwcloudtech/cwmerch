package models

import "time"

// Audit actions, namespaced by what they are about (the admin screen groups
// and translates them under audit.actions.*). Every recorded act is also
// logged, counted on the metrics and announced on Discord: "a notification
// on every user action". Reads are never audited.
const (
	AuditDatabaseCloned = "database.cloned"
	AuditSearchReplaced = "database.searchReplaced"
	AuditMediaImported  = "media.importedToDatabase"
	// AuditShopifyImported: a Shopify import (CSV files or Admin API) started.
	AuditShopifyImported = "shopify.imported"
	// AuditPrestashopImported: a PrestaShop import (from its database) started.
	AuditPrestashopImported = "prestashop.imported"
	// AuditOdooImported: an Odoo import (database or API) started.
	AuditOdooImported = "odoo.imported"
	// AuditMagentoImported: a Magento import (its database) started.
	AuditMagentoImported     = "magento.imported"
	AuditWooCommerceImported = "woocommerce.imported"
	AuditSignedIn            = "auth.signedIn"
	AuditSignedOut           = "auth.signedOut"

	AuditAccountRegistered           = "account.registered"
	AuditAccountConfirmed            = "account.confirmed"
	AuditAccountPasswordReset        = "account.passwordReset"
	AuditAccountUpdated              = "account.updated"
	AuditAccountEmailChangeRequested = "account.emailChangeRequested"
	AuditAccountEmailChanged         = "account.emailChanged"
	AuditAddressesUpdated            = "account.addressesUpdated"

	AuditUserRoleChanged    = "user.roleChanged"
	AuditUserUpdatedByAdmin = "user.updatedByAdmin"
	// an account exported with its password hash / imported from another instance
	AuditUserExported    = "user.exported"
	AuditUserImported    = "user.imported"
	AuditUserDeleted     = "user.deleted"
	AuditUserMFACleared  = "user.mfaCleared"
	AuditRootUserCreated = "user.rootCreated"

	AuditMFATOTPEnabled        = "mfa.totpEnabled"
	AuditMFATOTPDisabled       = "mfa.totpDisabled"
	AuditMFAWebAuthnRegistered = "mfa.webauthnRegistered"
	AuditMFAWebAuthnDeleted    = "mfa.webauthnDeleted"
	AuditApiKeyCreated         = "apiKey.created"
	AuditApiKeyDeleted         = "apiKey.deleted"

	AuditProductCreated     = "product.created"
	AuditProductUpdated     = "product.updated"
	AuditProductDeleted     = "product.deleted"
	AuditProductDuplicated  = "product.duplicated"
	AuditProductModelsSaved = "product.modelsSaved"
	AuditVariationSaved     = "variation.saved"
	AuditVariationDeleted   = "variation.deleted"
	AuditTermSaved          = "term.saved"
	AuditTermDeleted        = "term.deleted"
	AuditAttributeSaved     = "attribute.saved"
	AuditAttributeDeleted   = "attribute.deleted"
	AuditMediaUploaded      = "media.uploaded"
	AuditMediaAltUpdated    = "media.altUpdated"
	AuditMediaUpdated       = "media.updated"
	AuditMediaDeleted       = "media.deleted"

	AuditOrderPlaced        = "order.placed"
	AuditOrderCreated       = "order.created"
	AuditOrderUpdated       = "order.updated"
	AuditOrderStatusChanged = "order.statusChanged"
	AuditOrderDeleted       = "order.deleted"
	AuditOrderNoteAdded     = "order.noteAdded"
	AuditOrderNoteDeleted   = "order.noteDeleted"
	AuditOrderRefunded      = "order.refunded"
	AuditOrderEmailSent     = "order.emailSent"

	AuditCouponSaved   = "coupon.saved"
	AuditCouponDeleted = "coupon.deleted"

	AuditAnnouncementSaved   = "announcement.saved"
	AuditPagesSaved          = "pages.saved"
	AuditContentSaved        = "content.saved"
	AuditContentDeleted      = "content.deleted"
	AuditAnnouncementDeleted = "announcement.deleted"
	AuditTestimonialSaved    = "testimonial.saved"
	AuditTestimonialDeleted  = "testimonial.deleted"

	// The newsletter: settings, lists, subscribers, campaigns (Status: sent,
	// paused, resumed, cancelled...).
	AuditNewsletterSettingsSaved       = "newsletter.settingsSaved"
	AuditNewsletterListSaved           = "newsletter.listSaved"
	AuditNewsletterListDeleted         = "newsletter.listDeleted"
	AuditNewsletterSubscriberSaved     = "newsletter.subscriberSaved"
	AuditNewsletterSubscriberDeleted   = "newsletter.subscriberDeleted"
	AuditNewsletterSubscribersImported = "newsletter.subscribersImported"
	AuditNewsletterCampaignSaved       = "newsletter.campaignSaved"
	AuditNewsletterCampaignDeleted     = "newsletter.campaignDeleted"
	AuditNewsletterCampaignStatus      = "newsletter.campaignStatus"
	AuditProductFieldsSaved            = "productFields.saved"
	AuditCheckoutFieldsSaved           = "checkoutFields.saved"
	AuditStatesSaved                   = "states.saved"
	AuditDeliverySaved                 = "delivery.saved"
	AuditDeliveryCalendarSaved         = "deliveryCalendar.saved"
	AuditCurrencyLabelsSaved           = "currencyLabels.saved"
	AuditProductFieldsSynced           = "productFields.synced"

	AuditSettingsUpdated   = "settings.updated"
	AuditTaxSaved          = "tax.saved"
	AuditTaxDeleted        = "tax.deleted"
	AuditShippingSaved     = "shipping.saved"
	AuditShippingDeleted   = "shipping.deleted"
	AuditGatewayUpdated    = "gateway.updated"
	AuditEmailUpdated      = "email.updated"
	AuditAppearanceUpdated = "appearance.updated"
	AuditSEOUpdated        = "seo.updated"

	AuditReviewCreated  = "review.created"
	AuditReviewUpdated  = "review.updated"
	AuditReviewDeleted  = "review.deleted"
	AuditReviewReplied  = "review.replied"
	AuditCustomerUpdate = "customer.updated"

	AuditContactSent = "contact.sent"
	// AuditAICall is a question put to the assistant (or through the CWCloud adapter).
	AuditAICall = "ai.call"
)

// Audit subject types - what the action's subject_id points at.
const (
	AuditSubjectUser         = "user"
	AuditSubjectApiKey       = "apiKey"
	AuditSubjectCredential   = "credential"
	AuditSubjectAIConnection = "aiConnection"
	AuditSubjectProduct      = "product"
	AuditSubjectTerm         = "term"
	AuditSubjectAttribute    = "attribute"
	AuditSubjectMedia        = "media"
	AuditSubjectOrder        = "order"
	AuditSubjectCoupon       = "coupon"
	AuditSubjectAnnouncement = "announcement"
	AuditSubjectTestimonial  = "testimonial"
	AuditSubjectSetting      = "setting"
	AuditSubjectContent      = "content"
	AuditSubjectReview       = "review"
	AuditSubjectCustomer     = "customer"
	AuditSubjectMailList     = "mailList"
	AuditSubjectSubscriber   = "subscriber"
	AuditSubjectCampaign     = "campaign"
)

// AuditActions and AuditSubjectTypes feed the admin screen's filters.
var AuditActions = []string{
	AuditSignedIn, AuditSignedOut, AuditAccountRegistered, AuditAccountConfirmed, AuditAccountPasswordReset, AuditAccountUpdated,
	AuditAddressesUpdated, AuditUserRoleChanged, AuditUserUpdatedByAdmin, AuditUserExported, AuditUserImported, AuditUserDeleted, AuditUserMFACleared,
	AuditMFATOTPEnabled, AuditMFATOTPDisabled, AuditMFAWebAuthnRegistered, AuditMFAWebAuthnDeleted, AuditApiKeyCreated, AuditApiKeyDeleted,
	AuditProductCreated, AuditProductUpdated, AuditProductDeleted, AuditProductDuplicated, AuditProductModelsSaved, AuditVariationSaved, AuditVariationDeleted,
	AuditTermSaved, AuditTermDeleted, AuditAttributeSaved, AuditAttributeDeleted, AuditMediaUploaded, AuditMediaAltUpdated, AuditMediaUpdated, AuditMediaDeleted,
	AuditOrderPlaced, AuditOrderCreated, AuditOrderUpdated, AuditOrderStatusChanged, AuditOrderDeleted, AuditOrderNoteAdded,
	AuditOrderNoteDeleted, AuditOrderRefunded, AuditOrderEmailSent, AuditCouponSaved, AuditCouponDeleted,
	AuditAnnouncementSaved, AuditAnnouncementDeleted, AuditTestimonialSaved, AuditTestimonialDeleted, AuditProductFieldsSaved, AuditProductFieldsSynced, AuditCheckoutFieldsSaved, AuditStatesSaved, AuditDeliverySaved, AuditDeliveryCalendarSaved, AuditCurrencyLabelsSaved, AuditPagesSaved, AuditContentSaved, AuditContentDeleted, AuditSEOUpdated, AuditSearchReplaced, AuditMediaImported, AuditShopifyImported, AuditPrestashopImported, AuditOdooImported, AuditMagentoImported, AuditRootUserCreated,
	AuditSettingsUpdated, AuditTaxSaved, AuditTaxDeleted, AuditShippingSaved, AuditShippingDeleted, AuditGatewayUpdated,
	AuditEmailUpdated, AuditAppearanceUpdated, AuditReviewCreated, AuditReviewUpdated, AuditReviewDeleted, AuditReviewReplied,
	AuditCustomerUpdate, AuditContactSent, AuditAICall,
	AuditNewsletterSettingsSaved, AuditNewsletterListSaved, AuditNewsletterListDeleted, AuditNewsletterSubscriberSaved, AuditNewsletterSubscriberDeleted,
	AuditNewsletterSubscribersImported, AuditNewsletterCampaignSaved, AuditNewsletterCampaignDeleted, AuditNewsletterCampaignStatus,
}

var AuditSubjectTypes = []string{
	AuditSubjectUser, AuditSubjectApiKey, AuditSubjectCredential, AuditSubjectAIConnection, AuditSubjectProduct, AuditSubjectTerm,
	AuditSubjectAttribute, AuditSubjectMedia, AuditSubjectOrder, AuditSubjectCoupon, AuditSubjectAnnouncement, AuditSubjectTestimonial, AuditSubjectSetting, AuditSubjectContent, AuditSubjectReview, AuditSubjectCustomer,
	AuditSubjectMailList, AuditSubjectSubscriber, AuditSubjectCampaign,
}

// AuditEntry is one recorded act, as the superadmin screen reads it.
type AuditEntry struct {
	ID string `json:"id"`
	// UserID/OrganizationID are empty when the row's reference is null -
	// either the act had no actor/organization, or the row it pointed at has
	// since been deleted (see V10__add_audit_log.sql).
	UserID         string `json:"userId,omitempty"`
	OrganizationID string `json:"organizationId,omitempty"`
	// UserEmail is the acting account's email as it was when the act
	// happened, snapshotted into the entry rather than joined at read time:
	// renaming or deleting an account must not rewrite what the trail says
	// about what it did.
	UserEmail   string         `json:"userEmail,omitempty"`
	Action      string         `json:"action"`
	SubjectType string         `json:"subjectType"`
	SubjectID   string         `json:"subjectId,omitempty"`
	Detail      map[string]any `json:"detail,omitempty"`
	// IP is the caller's address, Geo where it is (when located).
	IP        string            `json:"ip,omitempty"`
	Geo       map[string]string `json:"geo,omitempty"`
	CreatedAt time.Time         `json:"createdAt"`
}

// AuditPage is one page of the trail plus what the screen needs to render its
// controls: the values its two filters offer, and whether a next page exists.
// The filter values are sent with the page rather than hardcoded in the UI so
// that an older screen against a newer API still offers everything the API
// can filter on.
type AuditPage struct {
	Entries      []AuditEntry `json:"entries"`
	Actions      []string     `json:"actions"`
	SubjectTypes []string     `json:"subjectTypes"`
	HasMore      bool         `json:"hasMore"`
}
