// Package cloud lists the customer's XenForo Cloud development sources.
package cloud

import (
	"context"
	"fmt"

	"github.com/xenforo-ltd/cli/internal/customerapi"
	"github.com/xenforo-ltd/cli/internal/ui"
)

func List(ctx context.Context) error {
	client, err := customerapi.NewClient()
	if err != nil {
		return err
	}
	subs, err := client.CloudSubscriptions(ctx)
	if err != nil {
		return err
	}
	if len(subs) == 0 {
		ui.PrintEmpty("No active Cloud subscriptions")
		return nil
	}
	for _, sub := range subs {
		ui.Printf("%d  %s  %s  %s\n", sub.ID, sub.Name, sub.Version, accessStatus(sub))
	}
	return nil
}

// accessStatus says how to use a subscription, or what is stopping it.
func accessStatus(sub customerapi.CloudSubscription) string {
	switch {
	case sub.CanDownload:
		return fmt.Sprintf("xf init my-forum --cloud %d", sub.ID)
	case sub.CanActivate && !sub.Activated:
		return "Activate local development in the customer area"
	default:
		return "Unavailable, check the subscription in the customer area"
	}
}
