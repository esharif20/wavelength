package gconnect

import (
	"context"
	"errors"
	"fmt"
	"github.com/esharif20/wavelength/services/api/internal/mail"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/calendar/v3"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
)

// RevokeURL is Google's token revocation endpoint.
const RevokeURL = "https://oauth2.googleapis.com/revoke"

// Google is the real OAuth client: the web client's id and secret, with the
// "postmessage" redirect that Google Identity Services' popup code flow uses.
type Google struct {
	Config    *oauth2.Config
	HTTP      *http.Client
	RevokeURL string // RevokeURL when empty (tests point it elsewhere)
}

// NewGoogle builds the client for the web OAuth client id and secret.
func NewGoogle(clientID, secret string) *Google {
	return &Google{HTTP: &http.Client{Timeout: 15 * time.Second}, Config: &oauth2.Config{
		ClientID: clientID, ClientSecret: secret, RedirectURL: "postmessage", Endpoint: google.Endpoint,
		Scopes: []string{"openid", "email", ScopeCalendar, ScopeDriveFile},
	}}
}

func (g *Google) ctx(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, g.HTTP)
}

func (g *Google) Exchange(ctx context.Context, code string) (Grant, error) {
	t, err := g.Config.Exchange(g.ctx(ctx), code)
	if err != nil {
		return Grant{}, err
	}
	id, _ := t.Extra("id_token").(string)
	scope, _ := t.Extra("scope").(string)
	return Grant{RefreshToken: t.RefreshToken, IDToken: id, Scopes: strings.Fields(scope)}, nil
}

// Revoke ends the grant at Google. A 400 is Google saying the token is
// already invalid (revoked by the owner in their Google account, say).
func (g *Google) Revoke(ctx context.Context, token string) error {
	u := g.RevokeURL
	if u == "" {
		u = RevokeURL
	}
	req, err := http.NewRequestWithContext(ctx, "POST", u, strings.NewReader(url.Values{"token": {token}}.Encode()))
	if err != nil {
		return errors.New("revoke: bad request")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := g.HTTP.Do(req)
	if err != nil {
		// *url.Error quotes the URL only; the token is in the body, but drop it anyway.
		return errors.New("revoke: transport error")
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == 200:
		return nil
	case res.StatusCode == 400:
		return ErrTokenInvalid
	default:
		return fmt.Errorf("revoke: status %d", res.StatusCode)
	}
}

// source is an access-token source for one refresh token.
func (g *Google) source(ctx context.Context, token string) option.ClientOption {
	return option.WithTokenSource(g.Config.TokenSource(g.ctx(ctx), &oauth2.Token{RefreshToken: token}))
}

func gone(err error) bool {
	var e *googleapi.Error
	return errors.As(err, &e) && (e.Code == 404 || e.Code == 410)
}

// tokenDead maps oauth2's refresh failure (invalid_grant) to ErrTokenInvalid.
func tokenDead(err error) error {
	var re *oauth2.RetrieveError
	if errors.As(err, &re) && re.ErrorCode == "invalid_grant" {
		return ErrTokenInvalid
	}
	return err
}

// GoogleCalendar writes the Wavelength secondary calendar.
type GoogleCalendar struct{ G *Google }

func (c GoogleCalendar) svc(ctx context.Context, token string) (*calendar.Service, error) {
	return calendar.NewService(ctx, c.G.source(ctx, token))
}

func (c GoogleCalendar) EnsureCalendar(ctx context.Context, token, id string) (string, error) {
	s, err := c.svc(ctx, token)
	if err != nil {
		return "", err
	}
	if id != "" {
		_, err := s.Calendars.Get(id).Context(ctx).Do()
		if err == nil {
			return id, nil
		}
		if !gone(err) {
			return "", tokenDead(err)
		}
	}
	cal, err := s.Calendars.Insert(&calendar.Calendar{Summary: CalendarName,
		Description: "Interviews and assessment deadlines Wavelength found in your recruiting email."}).Context(ctx).Do()
	if err != nil {
		return "", tokenDead(err)
	}
	return cal.Id, nil
}

func event(e mailEvent) *calendar.Event {
	return &calendar.Event{Summary: e.Title, Description: e.Description,
		Start:              &calendar.EventDateTime{DateTime: e.Start.UTC().Format(time.RFC3339)},
		End:                &calendar.EventDateTime{DateTime: e.End.UTC().Format(time.RFC3339)},
		ExtendedProperties: &calendar.EventExtendedProperties{Private: map[string]string{"wavelength_key": e.Key, "wavelength_version": e.Version}},
		// The script's reminders: a day and two hours before.
		Reminders: &calendar.EventReminders{UseDefault: false, ForceSendFields: []string{"UseDefault"},
			Overrides: []*calendar.EventReminder{{Method: "popup", Minutes: 24 * 60}, {Method: "popup", Minutes: 120}}},
	}
}

func (c GoogleCalendar) Upsert(ctx context.Context, token, calendarID string, e mailEvent) (string, error) {
	s, err := c.svc(ctx, token)
	if err != nil {
		return "", err
	}
	if e.CalendarEventID != "" {
		got, err := s.Events.Update(calendarID, e.CalendarEventID, event(e)).Context(ctx).Do()
		if err == nil {
			return got.Id, nil
		}
		if !gone(err) {
			return "", tokenDead(err)
		}
	}
	got, err := s.Events.Insert(calendarID, event(e)).Context(ctx).Do()
	if err != nil {
		return "", tokenDead(err)
	}
	return got.Id, nil
}

func (c GoogleCalendar) Delete(ctx context.Context, token, calendarID, eventID string) error {
	if eventID == "" {
		return nil
	}
	s, err := c.svc(ctx, token)
	if err != nil {
		return err
	}
	if err := s.Events.Delete(calendarID, eventID).Context(ctx).Do(); err != nil && !gone(err) {
		return tokenDead(err)
	}
	return nil
}

// GoogleDrive reads a picked file's name and type (drive.file sees only
// files the owner picked for this app or the app made).
type GoogleDrive struct{ G *Google }

func (d GoogleDrive) File(ctx context.Context, token, id string) (string, string, error) {
	s, err := drive.NewService(ctx, d.G.source(ctx, token))
	if err != nil {
		return "", "", err
	}
	f, err := s.Files.Get(id).Fields("name", "mimeType").SupportsAllDrives(true).Context(ctx).Do()
	if gone(err) {
		return "", "", ErrNotFound
	}
	if err != nil {
		return "", "", tokenDead(err)
	}
	return f.Name, f.MimeType, nil
}

type mailEvent = mail.CalEvent
