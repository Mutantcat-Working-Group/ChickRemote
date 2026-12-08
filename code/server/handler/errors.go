package handler

import "errors"

var errNotHandshake = errors.New("not handshake")
var errInvalidHandshake = errors.New("invalid handshake")
var errInvalidLink = errors.New("invalid link message")
var errUnknownLink = errors.New("unknown link")
var errLinkConflict = errors.New("link id conflict")
var errClientNotFound = errors.New("client not found")
var errTargetForbidden = errors.New("target forbidden")
