---
name: secure-code-review
description: "Professional techniques and methodology for secure code review."
metadata:
  version: "1.0.0"
  tags: [secure-code-review, penetration-testing]
---

# Secure Code Review

## Overview

Secure code review is an important method for identifying security vulnerabilities in code. This skill provides methods, tools, and best practices for secure code review.

## Review Scope

### 1. Input Validation

**Check items:**
- User input validation
- Parameter validation
- Data filtering
- Boundary checks

### 2. Output Encoding

**Check items:**
- XSS protection
- Output encoding
- Content Security Policy
- Response header settings

### 3. Authentication and Authorization

**Check items:**
- Authentication mechanisms
- Session management
- Permission control
- Password handling

### 4. Encryption and Keys

**Check items:**
- Data encryption
- Key management
- Hashing algorithms
- Random number generation

## Review Methods

### 1. Static Analysis

**Using SAST tools:**
```bash
# SonarQube
sonar-scanner

# Checkmarx
# Use the web interface

# Fortify
sourceanalyzer -b project build.sh
sourceanalyzer -b project -scan

# Semgrep
semgrep --config=auto .
```

### 2. Manual Review

**Review checklist:**
- [ ] Input validation
- [ ] Output encoding
- [ ] SQL injection
- [ ] XSS vulnerabilities
- [ ] Authentication and authorization
- [ ] Encryption usage
- [ ] Error handling
- [ ] Logging

### 3. Code Pattern Recognition

**Dangerous functions:**
```python
# Dangerous Python functions
eval()
exec()
pickle.loads()
os.system()
subprocess.call()
```

```java
// Dangerous Java functions
Runtime.exec()
ProcessBuilder()
Class.forName()
```

```php
// Dangerous PHP functions
eval()
exec()
system()
passthru()
```

## Common Vulnerability Patterns

### SQL Injection

**Dangerous code:**
```java
String query = "SELECT * FROM users WHERE id = " + userId;
Statement stmt = connection.createStatement();
ResultSet rs = stmt.executeQuery(query);
```

**Secure code:**
```java
String query = "SELECT * FROM users WHERE id = ?";
PreparedStatement stmt = connection.prepareStatement(query);
stmt.setInt(1, userId);
ResultSet rs = stmt.executeQuery();
```

### XSS Vulnerabilities

**Dangerous code:**
```javascript
document.innerHTML = userInput;
element.innerHTML = "<div>" + userInput + "</div>";
```

**Secure code:**
```javascript
element.textContent = userInput;
element.setAttribute("data-value", userInput);
// Or use an encoding library
element.innerHTML = escapeHtml(userInput);
```

### Command Injection

**Dangerous code:**
```python
import os
os.system("ping " + user_input)
```

**Secure code:**
```python
import subprocess
subprocess.run(["ping", "-c", "1", validated_input])
```

### Path Traversal

**Dangerous code:**
```java
String filePath = "/uploads/" + fileName;
File file = new File(filePath);
```

**Secure code:**
```java
String basePath = "/uploads/";
String fileName = Paths.get(fileName).getFileName().toString();
String filePath = basePath + fileName;
File file = new File(filePath);
if (!file.getCanonicalPath().startsWith(basePath)) {
    throw new SecurityException("Invalid path");
}
```

### Hardcoded Keys

**Dangerous code:**
```java
String apiKey = "1234567890abcdef";
String password = "admin123";
```

**Secure code:**
```java
String apiKey = System.getenv("API_KEY");
String password = keyStore.getPassword("db_password");
```

## Tool Usage

### SonarQube

```bash
# Start SonarQube
docker run -d -p 9000:9000 sonarqube

# Run scan
sonar-scanner \
  -Dsonar.projectKey=myproject \
  -Dsonar.sources=. \
  -Dsonar.host.url=http://localhost:9000
```

### Semgrep

```bash
# Install
pip install semgrep

# Run scan
semgrep --config=auto .

# Use rules
semgrep --config=p/security-audit .
```

### CodeQL

```bash
# Create database
codeql database create database --language=java --source-root=.

# Run query
codeql database analyze database security-and-quality.qls --format=sarif-latest
```

## Review Checklist

### Input Validation
- [ ] All user input is validated
- [ ] Whitelist validation is used
- [ ] Validate data types and ranges
- [ ] Handle special characters

### Output Encoding
- [ ] HTML output encoding
- [ ] URL encoding
- [ ] JavaScript encoding
- [ ] SQL parameterization

### Authentication and Authorization
- [ ] Strong password policy
- [ ] Secure session management
- [ ] Permission verification
- [ ] Multi-factor authentication

### Encryption
- [ ] Use strong encryption algorithms
- [ ] Secure key storage
- [ ] Encryption in transit
- [ ] Encryption at rest

### Error Handling
- [ ] Do not leak sensitive information
- [ ] Uniform error responses
- [ ] Log errors
- [ ] Exception handling

## Best Practices

### 1. Secure Coding Standards

- Follow OWASP Top 10
- Use secure coding guidelines
- Code review process
- Security training

### 2. Automated Tools

- Integrate SAST tools
- CI/CD security checks
- Automated scanning
- Result analysis

### 3. Code Review Process

- Peer review
- Security expert review
- Regular reviews
- Record issues

## Notes

- Combine tools and manual review
- Focus on business logic vulnerabilities
- Regularly update tool rules
- Build a secure coding culture
