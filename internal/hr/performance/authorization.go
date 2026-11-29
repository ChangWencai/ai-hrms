package performance

import (
	"context"
	"slices"

	"example.com/aihr/hrms/internal/platform/apperr"
)

type scopedEmployeeDirectory interface {
	ScopedEmployeeIDs(context.Context) (map[uint64]struct{}, error)
}

func (s *Service) reviewsInActorScope(ctx context.Context, reviews []Review) ([]Review, error) {
	directory, ok := s.employment.(scopedEmployeeDirectory)
	if !ok {
		return nil, apperr.PermissionDenied
	}
	scope, err := directory.ScopedEmployeeIDs(ctx)
	if err != nil {
		return nil, apperr.From(err)
	}
	if scope == nil {
		return reviews, nil
	}
	employments, err := s.employment.PayrollEmployments(ctx)
	if err != nil {
		return nil, apperr.From(err)
	}
	visibleEmployments := make(map[uint64]struct{}, len(employments))
	for _, employment := range employments {
		if _, allowed := scope[employment.EmployeeID]; allowed {
			visibleEmployments[employment.EmploymentID] = struct{}{}
		}
	}
	visible := make([]Review, 0, len(reviews))
	for _, review := range reviews {
		if _, allowed := visibleEmployments[review.SubjectEmploymentID]; allowed {
			visible = append(visible, review)
		}
	}
	return visible, nil
}

func (s *Service) isReviewSubject(ctx context.Context, review Review) (bool, error) {
	ids, err := s.employment.SelfEmploymentIDs(ctx)
	if err != nil {
		return false, apperr.From(err)
	}
	return slices.Contains(ids, review.SubjectEmploymentID), nil
}

func (s *Service) authorizeReviewRead(ctx context.Context, review Review, membershipID uint64) (bool, error) {
	subject, err := s.isReviewSubject(ctx, review)
	if err != nil {
		return false, err
	}
	if !subject && review.ReviewerMembershipID != membershipID {
		return false, apperr.NotFound
	}
	return subject, nil
}

type reviewerDirectory interface {
	MembershipExists(context.Context, uint64, uint64) (bool, error)
}

// Non-self reviews can only be created within the actor's employee scope.
// Assigning a different reviewer requires tenant-wide scope.
func (s *Service) authorizeReviewerAssignment(ctx context.Context, tenantID, actorID, reviewerID, employmentID uint64, reviewers reviewerDirectory) error {
	directory, ok := s.employment.(scopedEmployeeDirectory)
	if !ok {
		return apperr.PermissionDenied
	}
	scope, err := directory.ScopedEmployeeIDs(ctx)
	if err != nil {
		return apperr.From(err)
	}
	if scope != nil && (actorID != reviewerID || len(scope) == 0) {
		return apperr.PermissionDenied
	}
	if reviewerID != actorID {
		if reviewers == nil {
			return apperr.PermissionDenied
		}
		exists, err := reviewers.MembershipExists(ctx, tenantID, reviewerID)
		if err != nil {
			return apperr.From(err)
		}
		if !exists {
			return apperr.NotFound
		}
	}
	employments, err := s.employment.PayrollEmployments(ctx)
	if err != nil {
		return apperr.From(err)
	}
	for _, employment := range employments {
		if employment.EmploymentID == employmentID {
			if _, allowed := scope[employment.EmployeeID]; scope == nil || allowed {
				return nil
			}
			break
		}
	}
	return apperr.NotFound
}
