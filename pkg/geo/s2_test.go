package geo

import (
	"math"
	"testing"

	"github.com/golang/geo/s2"

	"github.com/stretchr/testify/require"
)

func TestCoveringSucceedsForValidLoop(t *testing.T) {
	// square shape polygon
	// d-c
	// | |
	// a-b
	pts := []s2.Point{
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.000, 0.000)),
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.000, 0.005)),
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.005, 0.005)),
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.005, 0.000)),
	}
	cells, err := Covering(pts)
	require.NoError(t, err)
	require.NotNil(t, cells)
}

func TestCoveringSuccessForOppositeWindingOrder(t *testing.T) {
	// square shape polygon
	// b-c
	// | |
	// a-d
	pts := []s2.Point{
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.000, 0.000)),
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.005, 0.000)),
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.005, 0.005)),
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.000, 0.005)),
	}
	cells, err := Covering(pts)
	require.NoError(t, err)
	require.NotNil(t, cells)
}

func TestCoveringFailsForIntersectingLoop(t *testing.T) {
	// hourglass shape polygon
	// c-b
	//  X
	// a-d
	pts := []s2.Point{
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.000, 0.000)),
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.005, 0.005)),
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.005, 0.005)),
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.005, 0.000)),
	}
	cells, err := Covering(pts)
	require.Error(t, err)
	require.Nil(t, cells)
}

func TestCoveringFailsForSharedVertexLoop(t *testing.T) {
	// L shape polygon
	// a-b+d
	//    |
	//    c
	pts := []s2.Point{
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.000, 0.000)),
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.000, 0.005)),
		s2.PointFromLatLng(s2.LatLngFromDegrees(-0.005, -0.005)),
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.000, 0.005)),
	}
	cells, err := Covering(pts)
	require.Error(t, err)
	require.Nil(t, cells)
}

func TestCoveringSucceedsForColinearLoop(t *testing.T) {
	// s2 implements a consistent perturbation model such
	// that no three points are ever considered to be collinear
	// line shape polygon
	// a-b-c-d
	pts := []s2.Point{
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.000, 0.000)),
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.000, 0.005)),
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.000, 0.010)),
		s2.PointFromLatLng(s2.LatLngFromDegrees(0.000, 0.015)),
	}
	cells, err := Covering(pts)
	require.NoError(t, err)
	require.NotNil(t, cells)
}

func TestValidateLatLng(t *testing.T) {
	require.NoError(t, ValidateLatLng(0, 0))
	require.NoError(t, ValidateLatLng(90, 180))
	require.NoError(t, ValidateLatLng(-90, -180))
	require.ErrorIs(t, ValidateLatLng(90.1, 0), ErrBadCoordSet)
	require.ErrorIs(t, ValidateLatLng(-90.1, 0), ErrBadCoordSet)
	require.ErrorIs(t, ValidateLatLng(0, 180.1), ErrBadCoordSet)
	require.ErrorIs(t, ValidateLatLng(0, -180.1), ErrBadCoordSet)
	require.ErrorIs(t, ValidateLatLng(90, math.NaN()), ErrBadCoordSet)
}
