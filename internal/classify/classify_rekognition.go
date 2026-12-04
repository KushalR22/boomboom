//go:build rekognition

// Optional cloud-ML backend for the classify stage, using AWS Rekognition.
// Enabled at runtime with CLASSIFIER=rekognition. The heuristic backend remains
// the default so the pipeline needs no external calls or credentials.
//
// Rekognition DetectFaces tells us if there's a prominent face (-> passport
// photo); DetectLabels gives tags like "Text", "Document", "Handwriting"
// (-> document / signature). The detected class still maps to a BoomBoomPaste
// preset rule via RuleFor, so classification continues to *drive the resize*.
package classify

import (
	"context"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/rekognition"
	rektypes "github.com/aws/aws-sdk-go-v2/service/rekognition/types"
)

// Rekognition classifies image bytes using AWS Rekognition. Falls back to the
// heuristic backend on any error so a demo never hard-fails.
func Rekognition(ctx context.Context, data []byte) (Result, error) {
	cfg, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		return Heuristic(data)
	}
	rek := rekognition.NewFromConfig(cfg)

	// 1) Faces -> portrait/passport.
	faces, ferr := rek.DetectFaces(ctx, &rekognition.DetectFacesInput{
		Image: &rektypes.Image{Bytes: data},
	})
	if ferr == nil && len(faces.FaceDetails) > 0 {
		id, rule := RuleFor(ClassPortrait)
		return Result{
			Class: ClassPortrait, Confidence: 0.95,
			Reason: fmt.Sprintf("Rekognition detected %d face(s) — passport/portrait rule", len(faces.FaceDetails)),
			RuleID: id, Rule: rule,
		}, nil
	}

	// 2) Labels -> document / signature.
	labels, lerr := rek.DetectLabels(ctx, &rekognition.DetectLabelsInput{
		Image:         &rektypes.Image{Bytes: data},
		MaxLabels:     aws.Int32(15),
		MinConfidence: aws.Float32(70),
	})
	if lerr == nil {
		var names []string
		for _, l := range labels.Labels {
			if l.Name != nil {
				names = append(names, strings.ToLower(*l.Name))
			}
		}
		joined := strings.Join(names, ",")
		switch {
		case strings.Contains(joined, "signature") || strings.Contains(joined, "handwriting"):
			id, rule := RuleFor(ClassSignature)
			return Result{Class: ClassSignature, Confidence: 0.9,
				Reason: "Rekognition labels indicate handwriting/signature", RuleID: id, Rule: rule}, nil
		case strings.Contains(joined, "document") || strings.Contains(joined, "text") || strings.Contains(joined, "id card"):
			id, rule := RuleFor(ClassDocument)
			return Result{Class: ClassDocument, Confidence: 0.85,
				Reason: "Rekognition labels indicate a document/ID", RuleID: id, Rule: rule}, nil
		}
	}

	// 3) Nothing decisive -> heuristic fallback.
	return Heuristic(data)
}
