// Copyright (c) HashiCorp, Inc.

package hoop

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// SCIMTokenStatus is the answer to GET /scim/token.
type SCIMTokenStatus struct {
	Configured  bool    `json:"configured"`
	SCIMBaseURL string  `json:"scim_base_url"`
	CreatedAt   *string `json:"created_at,omitempty"`
	RotatedAt   *string `json:"rotated_at,omitempty"`
}

// SCIMTokenCreated is the answer to POST /scim/token. Token is returned once.
type SCIMTokenCreated struct {
	Token       string `json:"token"`
	SCIMBaseURL string `json:"scim_base_url"`
	CreatedAt   string `json:"created_at"`
	RotatedAt   string `json:"rotated_at"`
}

// GetSCIMTokenStatus reads whether the organization has an active SCIM bearer token.
func (c *Client) GetSCIMTokenStatus() (*SCIMTokenStatus, error) {
	req, err := c.newRequest("GET", "/scim/token", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.send(req, http.StatusOK)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out SCIMTokenStatus
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("failed decoding SCIM token status, reason=%v", err)
	}
	return &out, nil
}

// CreateOrRotateSCIMToken creates or rotates the organization's SCIM 2.0 bearer token.
func (c *Client) CreateOrRotateSCIMToken() (*SCIMTokenCreated, error) {
	req, err := c.newRequest("POST", "/scim/token", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.send(req, http.StatusCreated)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out SCIMTokenCreated
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("failed decoding created SCIM token, reason=%v", err)
	}
	return &out, nil
}

// DeleteSCIMToken revokes the organization's active SCIM bearer token.
func (c *Client) DeleteSCIMToken() error {
	req, err := c.newRequest("DELETE", "/scim/token", nil)
	if err != nil {
		return err
	}
	return c.sendDiscard(req, http.StatusNoContent)
}
