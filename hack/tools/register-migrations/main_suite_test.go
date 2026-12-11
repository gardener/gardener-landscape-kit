// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package main_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestRegisterMigrations(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Register Migrations Suite")
}
