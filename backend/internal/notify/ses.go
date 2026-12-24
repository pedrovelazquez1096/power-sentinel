package notify

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
)

type sesSender struct {
	client *sesv2.Client
	from   string
	to     []string
}

// NewSESSender builds a sender using the default AWS credential chain.
func NewSESSender(ctx context.Context, region, from string, to []string) (Sender, error) {
	if from == "" || len(to) == 0 {
		return nil, errors.New("ses: from and to must be non-empty")
	}
	for _, a := range to {
		if a == "" {
			return nil, errors.New("ses: empty recipient address")
		}
	}
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return nil, fmt.Errorf("ses: load aws config: %w", err)
	}
	return &sesSender{client: sesv2.NewFromConfig(cfg), from: from, to: to}, nil
}

func (s *sesSender) Send(ctx context.Context, e Email) error {
	utf8 := aws.String("UTF-8")
	_, err := s.client.SendEmail(ctx, &sesv2.SendEmailInput{
		FromEmailAddress: aws.String(s.from),
		Destination:      &types.Destination{ToAddresses: s.to},
		Content: &types.EmailContent{Simple: &types.Message{
			Subject: &types.Content{Data: aws.String(e.Subject), Charset: utf8},
			Body: &types.Body{
				Text: &types.Content{Data: aws.String(e.Text), Charset: utf8},
				Html: &types.Content{Data: aws.String(e.HTML), Charset: utf8},
			},
		}},
	})
	return err
}
