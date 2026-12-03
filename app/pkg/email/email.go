package email

import (
	"fmt"
	"log"
	"os"
	"strconv"

	"github.com/flosch/pongo2/v6"
	"github.com/google/uuid"
	"github.com/resend/resend-go/v2"
	"github.com/wneessen/go-mail"
)

type Sender interface {
	SendEmail(to string, subject string, body string) error
}

type MailpitSender struct {
	client *mail.Client
}

type ResendSender struct {
	client *resend.Client
}

func NewEmailSender() (Sender, error) {
	env := os.Getenv("APP_ENV")

	if env == "production" {
		log.Println("Using Resend for email sending in production environment")
		apiKey := os.Getenv("RESEND_API_KEY")
		client := resend.NewClient(apiKey)
		return &ResendSender{client: client}, nil
	} else {
		log.Println("Using Mailpit for email sending in development environment")
		host := os.Getenv("TILI_SMTP_HOST")
		portStr := os.Getenv("TILI_SMTP_PORT")
		user := os.Getenv("TILI_SMTP_USER")
		pass := os.Getenv("TILI_SMTP_PASS")

		port, err := strconv.Atoi(portStr)
		if err != nil {
			return nil, err
		}

		options := []mail.Option{
			mail.WithPort(port),
		}

		if user != "" && pass != "" {
			options = append(options,
				mail.WithSMTPAuth(mail.SMTPAuthPlain),
				mail.WithUsername(user),
				mail.WithPassword(pass),
			)
		}

		if port == 1025 {
			options = append(options, mail.WithTLSPolicy(mail.NoTLS))
		} else {
			options = append(options, mail.WithSSLPort(true))
		}

		client, err := mail.NewClient(host, options...)
		if err != nil {
			return nil, err
		}

		return &MailpitSender{client: client}, nil
	}
}

// renderTemplate loads and executes a pongo2 template without terminating the server on error.
func renderTemplate(templatePath string, ctx pongo2.Context) (string, error) {
	tpl, err := pongo2.FromFile(templatePath)
	if err != nil {
		log.Printf("Erreur lors de la lecture du template (%s): %v", templatePath, err)
		return "", fmt.Errorf("erreur lors de la lecture du template %s: %w", templatePath, err)
	}

	content, err := tpl.Execute(ctx)
	if err != nil {
		log.Printf("Erreur lors de l'exécution du template (%s): %v", templatePath, err)
		return "", fmt.Errorf("erreur lors de l'exécution du template %s: %w", templatePath, err)
	}

	return content, nil
}

var getWelcomeEmailContent = func(name string, email string) (string, error) {
	return renderTemplate("html/welcome_email.html", pongo2.Context{
		"name":    name,
		"email":   email,
		"app_url": os.Getenv("APP_URL") + "/admin",
	})
}

var getNewPaymentLinkEmailContent = func(offer string, paymentLinkURL string) (string, error) {
	return renderTemplate("html/new_payment_link.html", pongo2.Context{
		"offer":            offer,
		"payment_link_url": paymentLinkURL,
	})
}

var getNewLicenseActiveEmailContent = func(licenseLink string) (string, error) {
	return renderTemplate("html/new_license_active.html", pongo2.Context{
		"license_link": licenseLink,
	})
}

var getResetPasswordEmailContent = func(resetLink string) (string, error) {
	return renderTemplate("html/reset_password.html", pongo2.Context{
		"reset_link": resetLink,
	})
}

var getNewProfileCreatedEmailContent = func(profileStoreID uuid.UUID, profileName string, profilePIN string) (string, error) {
	return renderTemplate("html/new_profile_created.html", pongo2.Context{
		"profile_store_id":    profileStoreID,
		"profile_name":        profileName,
		"profile_pin":         profilePIN,
		"manage_profile_link": os.Getenv("APP_URL") + "/admin/shop/" + profileStoreID.String() + "/profils",
	})
}

var getNewStoreCreatedEmailContent = func(storeName string, storeID uuid.UUID) (string, error) {
	return renderTemplate("html/new_store_created.html", pongo2.Context{
		"store_name": storeName,
		"store_link": os.Getenv("APP_URL") + "/admin/shop/" + storeID.String() + "/dashboard",
	})
}

// Public wrapper functions that call the mockable variables
func GetWelcomeEmailContent(name string, email string) (string, error) {
	return getWelcomeEmailContent(name, email)
}

func GetNewPaymentLinkEmailContent(offer string, paymentLinkURL string) (string, error) {
	return getNewPaymentLinkEmailContent(offer, paymentLinkURL)
}

func GetResetPasswordEmailContent(resetLink string) (string, error) {
	return getResetPasswordEmailContent(resetLink)
}

func GetNewLicenseActiveEmailContent(licenseLink string) (string, error) {
	return getNewLicenseActiveEmailContent(licenseLink)
}

func GetNewProfileCreatedEmailContent(profileStoreID uuid.UUID, profileName string, profilePIN string) (string, error) {
	return getNewProfileCreatedEmailContent(profileStoreID, profileName, profilePIN)
}

func GetNewStoreCreatedEmailContent(storeName string, storeID uuid.UUID) (string, error) {
	return getNewStoreCreatedEmailContent(storeName, storeID)
}

func (m *MailpitSender) SendEmail(to string, subject string, body string) error {
	msg := mail.NewMsg()
	msg.From("tili-service@local.dev")
	msg.To(to)
	msg.Subject(subject)
	msg.SetBodyString(mail.TypeTextHTML, body)
	return m.client.DialAndSend(msg)
}

func (r *ResendSender) SendEmail(to string, subject string, body string) error {
	params := &resend.SendEmailRequest{
		From:    "Tili-Services<no-reply@nduboi.fr>", // Todo change when we have tili domain and verify it with resend(default is domain nduboi.fr)
		To:      []string{to},
		Subject: subject,
		Html:    body,
	}

	r.client.Emails.Send(params)
	return nil
}
