#!/bin/bash

echo "================================"
echo "Friday AI Agent - Test Suite"
echo "================================"
echo ""

echo "Test 1: Simple Query"
./bin/friday "What is 5+5?" 2>&1 | tail -15
echo ""

echo "Test 2: Planning Task"
./bin/friday "What are the steps to improve code quality?" 2>&1 | tail -15
echo ""

echo "================================"
echo "All tests completed!"
echo "================================"
