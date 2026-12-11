package woo

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
)

// ImageAltMax bounds an image's alternative text.
const ImageAltMax = 300

// ImageAltUpdate is one image's new alternative text ("" removes it).
type ImageAltUpdate struct {
	ID  uint64 `json:"id"`
	Alt string `json:"alt"`
}

// ImageAltsMax is how many images one call may change.
const ImageAltsMax = 500

func cleanAlt(alt string) (string, error) {
	alt = strings.Join(strings.Fields(alt), " ")
	if len([]rune(alt)) > ImageAltMax {
		return "", refuse(http.StatusBadRequest, "errors.imageAltTooLong", "An alternative text is limited to 300 characters")
	}
	return alt, nil
}

// SetImageAlts writes the alternative text of images (WordPress's
// _wp_attachment_image_alt, so WordPress shows it too) and returns them.
// Every id must be an image of the media library.
func (s *Store) SetImageAlts(ctx context.Context, in []ImageAltUpdate) ([]Image, error) {
	if len(in) == 0 {
		return []Image{}, nil
	}
	if len(in) > ImageAltsMax {
		return nil, refuse(http.StatusBadRequest, "errors.tooManyImages", "500 images at most per call")
	}
	ids := make([]uint64, 0, len(in))
	alts := map[uint64]string{}
	for _, u := range in {
		alt, err := cleanAlt(u.Alt)
		if err != nil {
			return nil, err
		}
		if _, seen := alts[u.ID]; !seen {
			ids = append(ids, u.ID)
		}
		alts[u.ID] = alt
	}
	found, err := s.images(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if _, ok := found[id]; !ok {
			return nil, refuse(http.StatusNotFound, "errors.imageNotFound", "No image with this id in the media library")
		}
	}
	err = s.DB.InTx(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			if alts[id] == "" {
				if err := s.deletePostMeta(ctx, tx, id, "_wp_attachment_image_alt"); err != nil {
					return err
				}
				continue
			}
			if err := s.setPostMeta(ctx, tx, id, "_wp_attachment_image_alt", alts[id]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	after, err := s.images(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Image, 0, len(ids))
	for _, id := range ids {
		out = append(out, after[id])
	}
	return out, nil
}
